/**
 * 内容提取功能模块
 * 负责智能识别和提取网页主要内容区域
 */

(function (global) {
    const YOUTUBE_ID_RE = /^[A-Za-z0-9_-]{6,20}$/;

    // youTubeVideoID 只认视频页；频道/首页/搜索返回空，继续走通用正文提取。
    function youTubeVideoID(rawUrl) {
        try {
            const u = new URL(rawUrl);
            const host = u.hostname.toLowerCase();
            if (host === 'youtu.be') {
                const id = u.pathname.split('/').filter(Boolean)[0] || '';
                return YOUTUBE_ID_RE.test(id) ? id : '';
            }
            if (host !== 'youtube.com' && !host.endsWith('.youtube.com')) return '';
            if (u.pathname === '/watch') {
                const id = u.searchParams.get('v') || '';
                return YOUTUBE_ID_RE.test(id) ? id : '';
            }
            const m = u.pathname.match(/^\/(?:shorts|live|embed)\/([A-Za-z0-9_-]+)/);
            return m && YOUTUBE_ID_RE.test(m[1]) ? m[1] : '';
        } catch (_) {
            return '';
        }
    }

    function plainTextToMarkdown(text) {
        return String(text || '')
            .split(/\n{2,}/)
            .map((p) => p.replace(/\s*\n\s*/g, ' ').trim())
            .filter(Boolean)
            .join('\n\n');
    }

    // X Articles render inline images as media anchors. On the current X web client
    // the image nodes are lazy/unhydrated when Defuddle runs, so the markdown keeps
    // only an empty link: "[\n\n](https://x.com/<user>/article/<id>/media/<mediaId>)".
    // Replace those with real images resolved from X's TweetResultByRestId payload.
    const X_MEDIA_PLACEHOLDER_RE =
        /(?<!!)\[([^\[\]]{0,200}?)\]\(\s*(https?:\/\/(?:x|twitter)\.com\/(?:[A-Za-z0-9_]+|i)\/article\/\d+\/media\/(\d+))\s*\)/gi;
    const X_MEDIA_GENERIC_ALTS = new Set([
        '', '查看原图', 'view image', 'view original image', 'view original image on x'
    ]);

    function recoverXArticleMedia(markdown, mediaMap, fallbackAlt = 'Image') {
        const text = String(markdown || '');
        if (!text || !mediaMap || typeof mediaMap !== 'object') {
            return { content: text, changed: 0 };
        }
        let changed = 0;
        const content = text.replace(X_MEDIA_PLACEHOLDER_RE, (match, rawAlt, _url, mediaId) => {
            const imageUrl = mediaMap[mediaId];
            if (!imageUrl) return match;
            const altText = String(rawAlt || '').trim();
            const alt = X_MEDIA_GENERIC_ALTS.has(altText.toLowerCase()) ? fallbackAlt : altText;
            changed += 1;
            return `![${alt}](${imageUrl})`;
        });
        return { content, changed };
    }

    class ContentExtractor {
        constructor() {
            this.extractionRules = [];
            this.loadCustomRules();
        }

        /**
         * 从存储中加载自定义提取规则
         */
        loadCustomRules() {
            chrome.storage.sync.get(['extractionRules'], (result) => {
                if (result.extractionRules && Array.isArray(result.extractionRules)) {
                    this.extractionRules = result.extractionRules;
                }
            });
        }

        /**
         * 提取当前页面的主要内容
         * @param {number} tabId 标签页ID
         * @param {Object} options 提取选项
         * @returns {Promise<Object>} 提取的内容
         */
        async extractContent(tabId, options = {}) {
            try {
                // 获取页面URL，用于匹配自定义规则
                const tab = await this.getTabInfo(tabId);
                const url = tab.url;

                // YouTube 视频的正文在播放器数据里，Defuddle 只能拿到简介，
                // 这里改用页面 MAIN world 的字幕脚本，拿到真正的文字稿。
                if (youTubeVideoID(url) && typeof self.extractYouTubeTranscript === 'function') {
                    return this.withMetadataHeader(await this.extractYouTube(tabId, tab), tab);
                }

                // 检查是否有匹配的自定义规则
                const customRule = this.findMatchingRule(url);

                const result = customRule
                    // 使用自定义规则提取内容
                    ? await this.extractWithCustomRule(tabId, customRule)
                    // 使用通用算法提取内容
                    : await this.extractWithGeneralAlgorithm(tabId, options);

                // 在 Markdown 正文前补齐元信息（原文链接 / 标题 / 描述 / 作者）
                return this.withMetadataHeader(result, tab);
            } catch (error) {
                console.error('内容提取失败:', error);
                throw error;
            }
        }

        /**
         * 在 Markdown 正文前加上 YAML front matter 元信息
         * 保证抓下来的内容自带原文链接、标题、描述、作者等溯源信息
         * @param {Object} result 提取结果
         * @param {Object} tab 标签页信息
         * @returns {Object} 补充了元信息的提取结果
         */
        withMetadataHeader(result, tab) {
            if (!result || typeof result !== 'object') return result;

            // 页面真实 URL 优先用标签页地址（defuddle 只给 domain）
            const url = tab?.url || result.url || '';
            const title = (result.title || tab?.title || '').trim();
            const description = (result.description || '').trim();
            const author = (result.author || '').trim();
            const published = (result.published || '').trim();
            const site = (result.site || '').trim();

            const body = result.content || result.markdown || '';
            // 已经带 front matter 的内容不重复添加
            const hasFrontMatter = typeof body === 'string' && body.startsWith('---\n');
            const withHeader = hasFrontMatter
                ? body
                : this.buildFrontMatter({ title, url, description, author, published, site }) + body;

            return {
                ...result,
                url,
                title,
                description,
                content: withHeader,
                markdown: withHeader
            };
        }

        /**
         * 提取 YouTube 视频：简介 + 字幕文字稿。
         * 字幕通过 background.js 的 MAIN world 脚本读取（页面里才有
         * ytInitialPlayerResponse 和带登录态的 captions 请求）。
         */
        async extractYouTube(tabId, tab) {
            const data = await self.extractYouTubeTranscript(tabId);
            if (!data) {
                throw new Error('无法读取 YouTube 视频信息，请刷新页面后重试');
            }

            const description = (data.shortDescription || '').trim();
            const transcript = (data.transcript || '').trim();
            const parts = [];
            if (description) parts.push('## 视频简介\n\n' + description);
            if (transcript) parts.push('## 视频文字稿\n\n' + transcript);

            const body = parts.join('\n\n\n');
            if (!body) {
                throw new Error(data.hasCaptions ? '该视频的字幕暂时无法读取' : '该视频没有简介或字幕');
            }

            return {
                title: data.title || tab.title || '',
                description,
                url: tab.url || '',
                content: body,
                markdown: body,
                author: data.author || '',
                published: '',
                site: 'YouTube',
                language: data.languageCode || '',
                wordCount: body.length,
                image: '',
                favicon: '',
                domain: 'youtube.com',
                html: '',
                images: [],
                links: [],
                textLength: body.length
            };
        }

        /**
         * 构造 YAML front matter
         */
        buildFrontMatter(meta) {
            const esc = (v) => String(v).replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\r?\n/g, ' ').trim();
            const lines = ['---'];
            if (meta.title) lines.push(`title: "${esc(meta.title)}"`);
            if (meta.url) lines.push(`source: "${esc(meta.url)}"`);
            if (meta.author) lines.push(`author: "${esc(meta.author)}"`);
            if (meta.description) lines.push(`description: "${esc(meta.description)}"`);
            if (meta.published) lines.push(`published: "${esc(meta.published)}"`);
            if (meta.site) lines.push(`site: "${esc(meta.site)}"`);
            lines.push(`captured_at: "${new Date().toISOString()}"`);
            lines.push('---', '');
            return lines.join('\n') + '\n';
        }

        /**
         * 获取标签页信息
         * @param {number} tabId 标签页ID
         * @returns {Promise<Object>} 标签页信息
         */
        async getTabInfo(tabId) {
            return new Promise((resolve, reject) => {
                chrome.tabs.get(tabId, (tab) => {
                    if (chrome.runtime.lastError) {
                        reject(new Error(chrome.runtime.lastError.message));
                    } else {
                        resolve(tab);
                    }
                });
            });
        }

        /**
         * 查找匹配URL的自定义规则
         * @param {string} url 页面URL
         * @returns {Object|null} 匹配的规则或null
         */
        findMatchingRule(url) {
            return this.extractionRules.find(rule => {
                try {
                    const pattern = new RegExp(rule.urlPattern);
                    return pattern.test(url);
                } catch (e) {
                    console.error('规则匹配错误:', e);
                    return false;
                }
            });
        }

        /**
         * 使用自定义规则提取内容
         * @param {number} tabId 标签页ID
         * @param {Object} rule 自定义规则
         * @returns {Promise<Object>} 提取的内容
         */
        async extractWithCustomRule(tabId, rule) {
            return new Promise((resolve, reject) => {
                chrome.scripting.executeScript({
                    target: { tabId },
                    function: (selectors) => {
                        const result = {};

                        // 遍历选择器并提取内容
                        for (const key in selectors) {
                            const selector = selectors[key];
                            const elements = document.querySelectorAll(selector);

                            if (elements.length > 0) {
                                if (elements.length === 1) {
                                    // 单个元素
                                    result[key] = elements[0].innerText.trim();
                                } else {
                                    // 多个元素
                                    result[key] = Array.from(elements).map(el => el.innerText.trim());
                                }
                            }
                        }

                        // 添加页面元数据
                        result.title = document.title;
                        result.url = window.location.href;

                        return result;
                    },
                    args: [rule.selectors]
                }, (results) => {
                    if (chrome.runtime.lastError) {
                        reject(new Error(chrome.runtime.lastError.message));
                    } else if (!results || !results[0]) {
                        reject(new Error('内容提取失败'));
                    } else {
                        resolve(results[0].result);
                    }
                });
            });
        }

        /**
         * 使用通用算法提取内容
         * @param {number} tabId 标签页ID
         * @param {Object} options 提取选项
         * @returns {Promise<Object>} 提取的内容
         */
        /**
         * 确保 defuddle bundle 已注入到目标页面
         * @param {number} tabId 标签页ID
         * @returns {Promise<void>}
         */
        async ensureDefuddleInjected(tabId) {
            const isInjected = await new Promise((resolve) => {
                chrome.scripting.executeScript({
                    target: { tabId },
                    func: () => typeof window.__defuddleExtractAsync === 'function'
                }, (results) => {
                    resolve(results && results[0] && results[0].result === true);
                });
            });

            if (!isInjected) {
                await new Promise((resolve, reject) => {
                    chrome.scripting.executeScript({
                        target: { tabId },
                        files: ['lib/defuddle.bundle.js']
                    }, () => {
                        if (chrome.runtime.lastError) {
                            reject(new Error('注入 defuddle 失败: ' + chrome.runtime.lastError.message));
                        } else {
                            resolve();
                        }
                    });
                });
            }
        }

        /**
         * 使用通用算法提取内容（基于 defuddle）
         * @param {number} tabId 标签页ID
         * @param {Object} options 提取选项
         * @returns {Promise<Object>} 提取的内容
         */
        async extractWithGeneralAlgorithm(tabId, options) {
            // 确保 defuddle 已注入
            await this.ensureDefuddleInjected(tabId);

            const extracted = await new Promise((resolve, reject) => {
                chrome.scripting.executeScript({
                    target: { tabId },
                    func: async (opts) => {
                        // 调用 defuddle 异步提取（兼容需要异步拉取数据的站内提取器），直接返回 Markdown
                        const extractFn = window.__defuddleExtractAsync || window.__defuddleExtract;
                        const result = await extractFn({
                            markdown: true,
                            url: window.location.href,
                            standardize: true,
                            removeExactSelectors: true,
                            removePartialSelectors: true,
                            removeHiddenElements: true,
                            removeLowScoring: true,
                            removeSmallImages: true,
                            ...opts
                        });

                        // defuddle 不一定能拿到 description/author，用页面 meta 兜底
                        const meta = (sel, attr = 'content') => {
                            const el = document.querySelector(sel);
                            return (el && el.getAttribute(attr) || '').trim();
                        };
                        result.description = result.description
                            || meta('meta[name="description"]')
                            || meta('meta[property="og:description"]')
                            || meta('meta[name="twitter:description"]');
                        result.author = result.author
                            || meta('meta[name="author"]')
                            || meta('meta[property="article:author"]')
                            || meta('meta[name="twitter:creator"]');
                        result.pageUrl = window.location.href;
                        return result;
                    },
                    args: [options]
                }, (results) => {
                    if (chrome.runtime.lastError) {
                        reject(new Error(chrome.runtime.lastError.message));
                    } else if (!results || !results[0]) {
                        reject(new Error('内容提取失败'));
                    } else {
                        const d = results[0].result;
                        // 适配为原有格式，content 现在是 Markdown
                        // title/url 由调用方（background.js）从 tab 信息补充
                        resolve({
                            title: d.title || '',
                            description: d.description || '',
                            url: d.pageUrl || (d.domain ? ('https://' + d.domain) : ''),
                            content: d.content || '',           // Markdown
                            markdown: d.content || '',          // 冗余字段，明确标识为 Markdown
                            author: d.author || '',
                            published: d.published || '',
                            site: d.site || '',
                            language: d.language || '',
                            wordCount: d.wordCount || 0,
                            image: d.image || '',
                            favicon: d.favicon || '',
                            domain: d.domain || '',
                            // 向后兼容字段
                            html: '',
                            images: [],
                            links: [],
                            textLength: d.wordCount || 0
                        });
                    }
                });
            });

            // Defuddle 偶尔只拿到标题/简介（脚本渲染、特殊版式等）。正文过短，
            // 或明显短于页面可读文本时用 DOM 纯文本兜底，避免
            // “只提取到 title 和 description”。
            const body = (extracted.content || '').trim();
            if (body.length < 600) {
                const fallback = plainTextToMarkdown(await this.extractReadableText(tabId));
                const missingBody = body.length < 120;
                const likelyMetaOnly = fallback.length > body.length * 3;
                if (fallback.length > body.length && (missingBody || likelyMetaOnly)) {
                    extracted.content = fallback;
                    extracted.markdown = fallback;
                    extracted.textLength = fallback.length;
                    extracted.wordCount = fallback.length;
                }
            }

            // X Article inline media: restore images from X's own article payload
            // (media_id -> pbs.twimg.com URL), collected by background handleExtractCommand.
            if (options && options.xArticleMedia) {
                const recovered = recoverXArticleMedia(
                    extracted.content || '',
                    options.xArticleMedia,
                    options.xArticleMediaAlt || 'Image'
                );
                if (recovered.changed > 0) {
                    extracted.content = recovered.content;
                    extracted.markdown = recovered.content;
                    extracted.textLength = recovered.content.length;
                }
            }
            return extracted;
        }

        /**
         * 用页面 DOM 兜底读取正文：从常见正文容器里取最长的 innerText。
         */
        async extractReadableText(tabId) {
            return new Promise((resolve) => {
                chrome.scripting.executeScript({
                    target: { tabId },
                    func: () => {
                        const selectors = [
                            'article', '[role="article"]', 'main', '[role="main"]',
                            '.post-content', '.article-content', '.entry-content',
                            '.markdown-body', '#content', 'body'
                        ];
                        let best = '';
                        for (const selector of selectors) {
                            const el = document.querySelector(selector);
                            if (!el) continue;
                            const text = (el.innerText || el.textContent || '').trim();
                            if (text.length > best.length) best = text;
                        }
                        return best;
                    }
                }, (results) => {
                    if (chrome.runtime.lastError) {
                        resolve('');
                    } else {
                        resolve((results && results[0] && results[0].result) || '');
                    }
                });
            });
        }

        /**
         * 添加自定义提取规则
         * @param {Object} rule 规则对象
         * @returns {Promise<boolean>} 是否成功
         */
        async addCustomRule(rule) {
            // 验证规则格式
            if (!rule.name || !rule.urlPattern || !rule.selectors) {
                throw new Error('规则格式无效');
            }

            // 检查URL模式是否有效
            try {
                new RegExp(rule.urlPattern);
            } catch (e) {
                throw new Error('URL模式无效: ' + e.message);
            }

            // 添加规则
            this.extractionRules.push(rule);

            // 保存到存储
            return new Promise((resolve, reject) => {
                chrome.storage.sync.set({ extractionRules: this.extractionRules }, () => {
                    if (chrome.runtime.lastError) {
                        reject(new Error(chrome.runtime.lastError.message));
                    } else {
                        resolve(true);
                    }
                });
            });
        }

        /**
         * 删除自定义提取规则
         * @param {string} ruleName 规则名称
         * @returns {Promise<boolean>} 是否成功
         */
        async removeCustomRule(ruleName) {
            const initialLength = this.extractionRules.length;
            this.extractionRules = this.extractionRules.filter(rule => rule.name !== ruleName);

            // 如果没有变化，说明规则不存在
            if (initialLength === this.extractionRules.length) {
                return false;
            }

            // 保存到存储
            return new Promise((resolve, reject) => {
                chrome.storage.sync.set({ extractionRules: this.extractionRules }, () => {
                    if (chrome.runtime.lastError) {
                        reject(new Error(chrome.runtime.lastError.message));
                    } else {
                        resolve(true);
                    }
                });
            });
        }

        /**
         * 获取所有自定义提取规则
         * @returns {Array} 规则列表
         */
        getCustomRules() {
            return [...this.extractionRules];
        }
    }

    // 创建单例实例并导出到全局作用域
    global.contentExtractor = new ContentExtractor();
    global.ContentExtractor = ContentExtractor;
})(self);
