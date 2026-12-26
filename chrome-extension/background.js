/**
 * 后台脚本
 * 负责在浏览器后台运行，管理WebSocket连接和处理消息
 */

// 导入模块
importScripts('./lib/websocket.js', './lib/capture.js', './lib/extractor.js', './lib/logger.js');

// 初始化日志记录器
const logger = new Logger();

// 初始化模块实例（websocket.js 中已创建单例，这里复用，避免出现两个连接管理器）
const websocketManager = self.websocketManager;
const captureManager = new CaptureManager();
const contentExtractor = new ContentExtractor();

// 连接状态
let connectionStatus = {
    status: 'disconnected', // 添加status属性，初始值为'disconnected'
    connected: false,
    serverUrl: null,
    lastConnected: null,
    lastError: null
};

// 初始化后台脚本
function init() {
    // 设置初始图标为未连接状态（灰色）
    updateToolbarIcon('disconnected');

    // 监听来自弹出窗口和选项页面的消息
    chrome.runtime.onMessage.addListener(handleMessage);


    // 监听WebSocket连接状态变化
    websocketManager.on('status_change', handleConnectionStatusChange);


    // 监听WebSocket消息
    logger.log('background', 'info', '注册WebSocket消息监听器');
    websocketManager.on('message', handleWebSocketMessage);


    // 注册连接看门狗（MV3 Service Worker 随时可能被终止，靠 alarm 唤醒重连）
    setupConnectionWatchdog();

    // 加载设置并自动连接（如果启用）
    loadSettingsAndConnect();

}

// 连接看门狗：MV3 的 Service Worker 空闲 30 秒就会被回收，
// 一旦被回收，JS 里的重连定时器也随之消失，连接就再也起不来了。
// chrome.alarms 由浏览器托管，可以唤醒已休眠的 Service Worker。
const WATCHDOG_ALARM = 'grabby-connection-watchdog';

function setupConnectionWatchdog() {
    chrome.alarms.create(WATCHDOG_ALARM, {
        periodInMinutes: 0.5, // 30 秒，MV3 允许的最小周期
        delayInMinutes: 0.5
    });
}

chrome.alarms.onAlarm.addListener(async (alarm) => {
    if (alarm.name !== WATCHDOG_ALARM) return;
    await websocketManager.reconnectStateReady;
    const status = websocketManager.getStatus();
    if (!websocketManager.autoReconnect || status.status === 'connected' || status.status === 'connecting') return;
    connectToServer(false);
});

// Service Worker 被唤醒 / 浏览器启动 / 扩展更新后，都要恢复连接
chrome.runtime.onStartup.addListener(() => {
    logger.log('connection', 'info', '浏览器启动，尝试自动连接');
    setupConnectionWatchdog();
    loadSettingsAndConnect();
});

chrome.runtime.onInstalled.addListener(() => {
    logger.log('connection', 'info', '扩展安装/更新，尝试自动连接');
    setupConnectionWatchdog();
    loadSettingsAndConnect();
});

// 加载设置并自动连接
async function loadSettingsAndConnect() {
    await websocketManager.reconnectStateReady;
    chrome.storage.sync.get(['serverUrl', 'autoConnect'], (result) => {
        // 确保WebSocketManager实例有最新的serverUrl
        if (result.serverUrl) {
            websocketManager.serverUrl = result.serverUrl;

        }

        // 未显式关闭时默认自动连接
        if (websocketManager.autoReconnect && result.serverUrl) {
            // 自动连接
            connectToServer(false);
        }
    });
}

// 处理消息
function handleMessage(message, sender, sendResponse) {
    // 截图合成请求由 offscreen 文档处理；这里若也应答，会与它抢同一条响应。
    if (message && message.target === 'offscreen') return;

    switch (message.action) {
        case 'connect':
            connectToServer()
                .then(status => sendResponse(status))
                .catch(error => sendResponse({ success: false, error: error.message }));
            return true; // 异步响应
        case 'disconnect':
            disconnectFromServer()
                .then(status => sendResponse(status))
                .catch(error => sendResponse({ success: false, error: error.message }));
            return true; // 异步响应
        case 'getStatus':
            const response = {
                success: true,
                status: { ...connectionStatus, autoReconnect: websocketManager.autoReconnect }
            };
            sendResponse(response);
            return true; // 异步响应
        case 'captureTab':
            captureCurrentTab(message.options)
                .then(result => sendResponse({ success: true, result }))
                .catch(error => sendResponse({ success: false, error: error.message }));
            return true; // 异步响应
        case 'extractContent':
            extractTabContent(message.options)
                .then(result => sendResponse({ success: true, result }))
                .catch(error => sendResponse({ success: false, error: error.message }));
            return true; // 异步响应
        case 'settings_updated':
            // 设置已更新，直接调用WebSocketManager的updateConfig方法
            // 这样可以确保当配置被清空时，WebSocket连接会立即断开
            websocketManager.updateConfig();
            sendResponse({ success: true });
            break;
        default:
            sendResponse({ success: false, error: '未知操作' });
    }
}

// 连接到服务器
async function connectToServer(manual = true) {
    try {
        await websocketManager.connect(manual);
        // 获取实际的连接状态
        const status = websocketManager.getStatus();
        logger.log('connection', 'debug', 'connectToServer状态', { status });

        // 检查连接状态
        if (status.status === 'connected') {
            return { success: true };
        } else if (status.status === 'error') {
            return { success: false, error: '连接失败: ' + (status.errorMessage || '未知错误') };
        } else {
            // 如果状态不是connected，但也没有明确的错误
            return { success: false, error: '连接状态: ' + status.status };
        }
    } catch (error) {
        logger.error('connection', '连接服务器失败', { error: error.message });
        return { success: false, error: error.message };
    }
}

// 断开服务器连接
async function disconnectFromServer() {
    try {
        await websocketManager.disconnect();
        return { success: true };
    } catch (error) {
        logger.error('connection', '断开连接失败', { error: error.message });
        return { success: false, error: error.message };
    }
}

// 状态到图标文件的映射
const STATUS_ICON_MAP = {
    connected: 'connected',
    error: 'error',
    disconnected: 'disconnected',
    connecting: 'disconnected'
};

// 更新工具栏图标
function updateToolbarIcon(status) {
    const iconSuffix = STATUS_ICON_MAP[status] || 'disconnected';
    const iconPaths = {
        '16': `icons/icon16_${iconSuffix}.png`,
        '48': `icons/icon48_${iconSuffix}.png`,
        '128': `icons/icon128_${iconSuffix}.png`
    };
    chrome.action.setIcon({ path: iconPaths });
}

// 处理WebSocket连接状态变化
function handleConnectionStatusChange(status) {
    // 确保status对象包含所需属性
    if (!status) status = {};

    connectionStatus = {
        status: status.status || (status.connected ? 'connected' : 'disconnected'), // 确保status属性存在
        connected: status.connected || status.status === 'connected',
        serverUrl: status.serverUrl || websocketManager.serverUrl,
        lastConnected: (status.connected || status.status === 'connected') ? new Date().toISOString() : connectionStatus.lastConnected,
        autoReconnect: websocketManager.autoReconnect,
        lastError: status.error || status.errorMessage || null
    };

    // 更新工具栏图标以反映连接状态
    updateToolbarIcon(connectionStatus.status);

    // 通知弹出窗口连接状态变化
    try {
        chrome.runtime.sendMessage({
            action: 'connectionStatusChanged',
            status: connectionStatus
        }).catch(() => {
            // 弹出窗口可能未打开，忽略错误
            logger.log('background', 'debug', '弹出窗口未打开，忽略状态更新消息');
        });
    } catch (error) {
        // 静默处理发送消息失败的情况
        logger.log('background', 'error', '发送状态更新消息失败', { error: error.message });
    }
}

// 处理接收到的WebSocket消息
async function handleWebSocketMessage(message) {
    logger.log('background', 'debug', '收到WebSocket消息', { message });

    try {
        // 根据消息格式处理
        let data;
        if (message && message.data) {
            // 检查是否是从websocket.js传递过来的包装消息
            if (message.data && message.data.command && message.originalEvent) {
                data = message.data; // 直接使用包装中的data字段
            }
            // 如果消息是对象且包含data属性
            else if (typeof message.data === 'string') {
                // 如果data是字符串，尝试解析JSON
                try {
                    data = JSON.parse(message.data);
                } catch (error) {
                    logger.error('websocket', '解析JSON失败', { error: error.message });
                    data = message.data; // 如果解析失败，使用原始字符串
                }
            } else if (typeof message.data === 'object') {
                // 如果data已经是对象，直接使用
                logger.log('background', 'debug', 'handleWebSocketMessage -> data是对象，直接使用', { message });
                data = message.data;
            }
        } else if (typeof message === 'object') {
            // 消息本身可能就是数据
            logger.log('background', 'debug', 'handleWebSocketMessage -> 消息本身作为数据使用', { message });
            data = message;
        }

        // 确保data是有效的
        if (!data || typeof data !== 'object') {
            logger.warn('websocket', '收到无效消息格式', { message });
            return;
        }

        logger.log('background', 'debug', 'handleWebSocketMessage -> 处理后的data', { data });

        // 检查消息来源是否为ws_command
        if (data.source === 'ws_command') {
            logger.log('background', 'debug', '收到来自websocket_send_command的消息', { data });
            // 处理来自websocket_send_command的消息
            logger.log('background', 'debug', '收到websocket_send_command指令', { action: data.action, command: data.command, url: data.url });
            if (data.command === 'open' && data.url) {
                await handleCaptureCommand(data);
                return;
            }

            const responseMessage = {
                type: 'response',
                message_id: data.message_id,
                success: true,
                content: data // 将原始消息内容一并返回
            };
            // 返回默认消息回服务器
            logger.log('background', 'debug', '返回默认消息回服务器', { responseMessage });
            websocketManager.sendMessage(responseMessage);
            return;
        }

        // 处理标准指令格式的消息
        const command = data.command;
        logger.debug('background', '检查command字段', { command });
        if (command) {
            logger.debug('background', '处理command', { command });
            switch (command) {
                case 'capture':
                    logger.debug('background', '执行capture命令');
                    await handleCaptureCommand(data);
                    break;
                case 'extract':
                    logger.debug('background', '执行extract命令');
                    await handleExtractCommand(data);
                    break;

                case 'navigate':
                    logger.debug('background', '执行navigate命令');
                    await handleNavigateCommand(data);
                    break;

                case 'open':
                    logger.debug('background', '执行open命令');
                    await handleOpenCommand(data);
                    break;

                case 'intercept':
                    logger.debug('background', '执行intercept命令');
                    await handleInterceptCommand(data);
                    break;

                case 'uiAction':
                    logger.debug('background', '执行uiAction命令');
                    await handleUiActionCommand(data);
                    break;

                case 'runPageScript':
                    logger.debug('background', '执行runPageScript命令');
                    await handleRunPageScriptCommand(data);
                    break;

                case 'fetchInPage':
                    logger.debug('background', '执行fetchInPage命令');
                    await handleFetchInPageCommand(data);
                    break;

                default:
                    const responseMessage = {
                        type: 'response',
                        message_id: data.message_id,
                        success: false,
                        error: `未知指令: ${command}`,
                        content: data // 将原始消息内容一并返回
                    };
                    logger.warn('websocket', '未知指令', { command });
                    websocketManager.sendMessage(responseMessage);
            }
        } else {
            logger.warn('websocket', '消息中没有command字段', { data });
        }
    } catch (error) {
        logger.error('websocket', '处理WebSocket消息失败', { error: error.message });
    }
}

// 处理截图指令
async function handleCaptureCommand(data) {
    logger.log('capture', 'info', '开始处理截图指令', data);
    try {
        let targetTabId = null;

        // 如果指定了URL，先导航到该URL
        if (data.url) {
            logger.log('capture', 'info', '准备导航到URL', { url: data.url });
            const tab = await navigateToUrl(data.url);
            targetTabId = tab.id;
            logger.log('capture', 'info', 'URL导航完成', { tabId: targetTabId });
        }

        // 执行截图
        const captureOptions = {
            fullPage: data.fullPage !== false,
            area: data.area || null
        };
        logger.log('capture', 'info', '准备执行截图', captureOptions);

        const captureResult = await captureCurrentTab(captureOptions, targetTabId);
        const responseMessage = {
            success: true, type: 'response',
            message_id: data.message_id,
            command: 'capture',
            success: true,
            result: captureResult
        }
        // 发送结果回服务器（不要把 base64 图片写进日志）
        logger.log('capture', 'info', '截图完成,准备发送截图结果到服务器', {
            url: captureResult.url,
            title: captureResult.title,
            format: captureResult.format,
            quality: captureResult.quality,
            imageBytes: captureResult.imageData ? captureResult.imageData.length : 0
        });
        websocketManager.sendMessage(responseMessage);
    } catch (error) {
        // 记录错误日志
        logger.error('capture', '截图失败', { url: data.url || '', error: error.message });
        // 发送错误回服务器
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'capture',
            success: false,
            error: error.message
        });
    }
}

// 处理内容提取指令
async function handleExtractCommand(data) {
    let targetTabId = null;
    let shouldCloseTab = false;
    let xInterceptScriptId = '';
    let xInterceptHost = '';
    let xArticleMedia = null;

    try {
        logger.log('extract', 'info', '开始处理内容提取指令', { message_id: data.message_id, url: data.url });

        const extractingXArticle = !!data.url && isXArticleUrl(data.url);
        if (extractingXArticle) {
            // X Articles put inline images in the GraphQL TweetResultByRestId payload
            // (`media_entities`); the current web client leaves <img> unhydrated in the
            // DOM at extraction time, so hijack the response before navigating.
            try {
                const reg = await ensureInterceptScriptsRegistered(data.url, { exactHost: true });
                xInterceptScriptId = reg.scriptId;
                xInterceptHost = reg.host;
                await setInterceptPatterns(reg.host, ['TweetResultByRestId'], 180000);
            } catch (e) {
                logger.log('extract', 'warn', 'X 文章媒体捕获注册失败', { error: e.message });
            }
        }

        // 如果指定了URL，先导航到新标签页（默认后台静默打开，不抢焦点）
        if (data.url) {
            logger.log('extract', 'info', '准备导航到URL', { url: data.url, visible: data.visible === true });
            const tab = await navigateToUrl(data.url, data.visible === true);
            targetTabId = tab.id;
            shouldCloseTab = true;
            logger.log('extract', 'info', 'URL导航完成', { tabId: targetTabId });
        }

        if (extractingXArticle) {
            const deadline = Date.now() + 8000;
            const captures = [];
            while (Date.now() < deadline) {
                const batch = await flushCaptures(targetTabId);
                if (batch.length) captures.push(...batch);
                if (Object.keys(extractXArticleMediaMap(captures)).length > 0) break;
                await sleep(300);
            }
            const mediaMap = extractXArticleMediaMap(captures);
            if (Object.keys(mediaMap).length > 0) {
                xArticleMedia = mediaMap;
                logger.log('extract', 'info', 'X 文章媒体映射已捕获', {
                    url: data.url, mediaCount: Object.keys(mediaMap).length
                });
            } else {
                logger.log('extract', 'warn', '未捕获到 X 文章媒体映射', { url: data.url, captures: captures.length });
            }
        }

        // 执行内容提取（用导航返回的 tabId，避免用户切走标签页导致提取错误页面）
        const extractOptions = {
            extractImages: data.extractImages !== false,
            extractLinks: data.extractLinks !== false,
            customSelectors: data.selectors || null,
            xArticleMedia: xArticleMedia || undefined,
            xArticleMediaAlt: data.xArticleMediaAlt || 'Image'
        };

        logger.log('extract', 'info', '准备执行内容提取', { tabId: targetTabId, ...extractOptions });
        const extractResult = await extractTabContent(extractOptions, targetTabId);
        logger.log('extract', 'info', '内容提取完成', summarizeExtractResult(extractResult));

        // 发送结果回服务器
        logger.log('extract', 'info', '准备发送提取结果到服务器');
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'extract',
            success: true,
            result: extractResult
        });
        logger.log('extract', 'info', '提取结果已发送到服务器');
    } catch (error) {
        logger.error('extract', '内容提取失败', { url: data.url || '', error: error.message });

        // 发送错误回服务器
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'extract',
            success: false,
            error: error.message
        });
        logger.log('extract', 'error', '错误信息已发送到服务器');
    } finally {
        if (xInterceptScriptId) {
            await unregisterInterceptScripts(xInterceptScriptId);
        }
        if (xInterceptHost) {
            await clearInterceptPatterns(xInterceptHost);
        }
        // 如果是新打开的标签页，提取完成后自动关闭
        if (shouldCloseTab && targetTabId !== null) {
            try {
                await chrome.tabs.remove(targetTabId);
                logger.log('extract', 'info', '已关闭临时标签页', { tabId: targetTabId });
            } catch (e) {
                logger.log('extract', 'warn', '关闭临时标签页失败', { tabId: targetTabId, error: e.message });
            }
        }
    }
}

// 处理导航指令
async function handleNavigateCommand(data) {
    try {
        if (!data.url) {
            throw new Error('URL不能为空');
        }

        await navigateToUrl(data.url);

        // 发送结果回服务器
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'navigate',
            success: true,
            url: data.url
        });
    } catch (error) {
        // 发送错误回服务器
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'navigate',
            success: false,
            error: error.message
        });
    }
}

// 处理打开URL指令 (来自websocket_send_command)
async function handleOpenCommand(data) {
    try {
        if (!data.url) {
            throw new Error('URL不能为空');
        }

        await navigateToUrl(data.url);

        // 发送结果回服务器
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id || 'open_' + Date.now(), // 确保有ID，即使原始消息没有提供
            command: 'open',
            success: true,
            url: data.url
        });
    } catch (error) {
        // 发送错误回服务器
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id || 'open_' + Date.now(),
            command: 'open',
            success: false,
            error: error.message
        });
    }
}

// ===== intercept 命令：早注入捕获页面 XHR/GraphQL 响应 =====
// 设计见 docs/browser-executor-plan.md §4.3。
// hook(MAIN world) 捕获响应 -> postMessage -> bridge(ISOLATED) 缓冲 ->
// background flush 取回 -> 回传服务端，服务端适配器按 operation 名过滤解析。

// 确保 document_start 捕获脚本已为目标 host 注册（幂等）
async function ensureInterceptScriptsRegistered(targetUrl, opts = {}) {
    let host;
    try {
        host = new URL(targetUrl).hostname;
    } catch (_) {
        throw new Error('intercept: 非法 URL');
    }

    let matches;
    let scriptId;
    if (opts.exactHost) {
        // 精确主机模式：只注入目标 host（如 search.google.com），
        // 不扩散到整个主域（否则会挂到所有 google.com / bing.com 页面）。
        matches = [`*://${host}/*`];
        scriptId = `grabby-intercept-host-${host.replace(/[^a-zA-Z0-9.-]/g, '_')}`;
    } else {
        // 取主域，匹配子域（如 x.com / api.x.com）
        const parts = host.split('.');
        const base = parts.length >= 2 ? parts.slice(-2).join('.') : host;
        matches = [`*://${base}/*`, `*://*.${base}/*`];
        scriptId = `grabby-intercept-${base}`;
    }

    const existing = await chrome.scripting.getRegisteredContentScripts({ ids: [scriptId + '-hook', scriptId + '-bridge'] }).catch(() => []);
    if (existing && existing.length >= 2) return { scriptId, host, matches }; // 已注册

    // 先尝试反注册残留，避免重复注册报错
    try {
        await chrome.scripting.unregisterContentScripts({ ids: [scriptId + '-hook', scriptId + '-bridge'] });
    } catch (_) {}

    await chrome.scripting.registerContentScripts([
        {
            id: scriptId + '-hook',
            matches,
            js: ['content/intercept-hook.js'],
            runAt: 'document_start',
            world: 'MAIN'
        },
        {
            id: scriptId + '-bridge',
            matches,
            js: ['content/intercept-bridge.js'],
            runAt: 'document_start',
            world: 'ISOLATED'
        }
    ]);
    logger.log('intercept', 'info', '已注册捕获脚本', { host, matches });
    return { scriptId, host, matches };
}

// 反注册本次 intercept 注册的捕获脚本，避免长期挂在无关页面上。
async function unregisterInterceptScripts(scriptId) {
    if (!scriptId) return;
    try {
        await chrome.scripting.unregisterContentScripts({ ids: [scriptId + '-hook', scriptId + '-bridge'] });
    } catch (_) {}
}

// 把本次捕获规则预写入 storage.local，供 bridge 在 document_start 下发给 hook。
// 用 storage.local（content script 可读）；session 存储默认不对 content script 开放。
const INTERCEPT_CONFIG_KEY = 'grabby:intercept:configs';

async function setInterceptPatterns(host, patterns, ttlMs) {
    if (!host) return;
    try {
        const cur = (await chrome.storage.local.get(INTERCEPT_CONFIG_KEY))[INTERCEPT_CONFIG_KEY] || {};
        cur[host] = {
            patterns: Array.isArray(patterns) ? patterns.filter((p) => typeof p === 'string' && p !== '') : [],
            expiresAt: Date.now() + (ttlMs || 180000)
        };
        await chrome.storage.local.set({ [INTERCEPT_CONFIG_KEY]: cur });
    } catch (_) {}
}

async function clearInterceptPatterns(host) {
    if (!host) return;
    try {
        const cur = (await chrome.storage.local.get(INTERCEPT_CONFIG_KEY))[INTERCEPT_CONFIG_KEY] || {};
        delete cur[host];
        await chrome.storage.local.set({ [INTERCEPT_CONFIG_KEY]: cur });
    } catch (_) {}
}

// 捕获记录是否命中调用方给的 URL 子串规则。空规则 = 全部命中。
// 站点差异放在调用方（服务端适配器），hook 自身保持通用。
function urlMatchesPatterns(url, patterns) {
    if (!Array.isArray(patterns) || patterns.length === 0) return true;
    return patterns.some((p) => typeof p === 'string' && p !== '' && url.includes(p));
}

// 把一条捕获记录裁成回传格式（可选去掉 body）。
function shapeCapture(item, includeBodies, maxBodyBytes) {
    const body = typeof item.body === 'string' ? item.body : '';
    const out = {
        url: item.url,
        status: item.status,
        method: item.method,
        ts: item.ts
    };
    if (includeBodies) {
        out.body = body.length > maxBodyBytes ? body.slice(0, maxBodyBytes) : body;
        out.bodyBytes = body.length;
        out.bodyTruncated = body.length > maxBodyBytes;
    }
    return out;
}

// 向 bridge 请求当前缓冲的捕获并清空
function flushCaptures(tabId) {
    return new Promise((resolve) => {
        chrome.tabs.sendMessage(tabId, { type: 'grabby:flush', drain: true }, (resp) => {
            if (chrome.runtime.lastError || !resp || !resp.ok) {
                resolve([]);
                return;
            }
            resolve(resp.captures || []);
        });
    });
}

// X Article URLs (x.com/<user>/article/<id> or x.com/i/article/<id>)
function isXArticleUrl(rawUrl) {
    return /^https?:\/\/(?:www\.|mobile\.)?(?:x|twitter)\.com\/(?:i\/article\/\d+|[A-Za-z0-9_]+\/article\/\d+)/i.test(
        String(rawUrl || '')
    );
}

// Walk a captured GraphQL body and collect article media_id -> original image URL.
// X sends article images in `article.article_results.result.media_entities` of
// TweetResultByRestId; each entry has media_id + media_info.original_img_url.
function extractXArticleMediaMapFromJson(payload, out) {
    if (!payload || typeof payload !== 'object') return;
    if (Array.isArray(payload)) {
        for (const item of payload) extractXArticleMediaMapFromJson(item, out);
        return;
    }
    if (Array.isArray(payload.media_entities)) {
        for (const ent of payload.media_entities) {
            if (!ent || typeof ent !== 'object') continue;
            const mediaId = String(ent.media_id || '');
            const info = ent.media_info || {};
            let url = typeof info.original_img_url === 'string' ? info.original_img_url : '';
            if (mediaId && url && !out[mediaId]) {
                url += (url.includes('?') ? '&' : '?') + 'name=orig';
                out[mediaId] = url;
            }
        }
    }
    for (const value of Object.values(payload)) {
        extractXArticleMediaMapFromJson(value, out);
    }
}

function extractXArticleMediaMap(captures) {
    const out = {};
    for (const item of captures || []) {
        const body = item && typeof item.body === 'string' ? item.body : '';
        if (!body || !body.includes('media_entities')) continue;
        try {
            extractXArticleMediaMapFromJson(JSON.parse(body), out);
        } catch (_) {}
    }
    return out;
}

function sleep(ms) {
    return new Promise((resolve) => setTimeout(resolve, ms));
}

async function handleInterceptCommand(data) {
    let targetTabId = null;
    let previousActiveTabId = null;
    let scriptId = null;
    let interceptHost = null;
    const params = data.params || {};
    const patterns = Array.isArray(params.patterns)
        ? params.patterns.filter((p) => typeof p === 'string' && p !== '')
        : [];
    const scrollRounds = Number.isInteger(params.scrollRounds) ? params.scrollRounds : 6;
    const scrollDelayMs = Number.isInteger(params.scrollDelayMs) ? params.scrollDelayMs : 1500;
    const maxCaptures = Number.isInteger(params.maxCaptures) ? params.maxCaptures : 200;
    const timeoutMs = Number.isInteger(params.timeoutMs) ? params.timeoutMs : 30000;
    const waitForRequest = params.waitForRequest === true;
    const includeBodies = params.includeBodies !== false;
    const maxBodyBytes = Number.isInteger(params.maxBodyBytes) ? params.maxBodyBytes : 262144;
    const visible = data.visible === true;

    try {
        if (!data.url) throw new Error('intercept: URL 不能为空');
        logger.log('intercept', 'info', '开始 intercept', {
            url: data.url, visible, scrollRounds, waitForRequest, patterns
        });

        const reg = await ensureInterceptScriptsRegistered(data.url, { exactHost: params.exactHost === true });
        scriptId = reg.scriptId;
        interceptHost = reg.host;
        await setInterceptPatterns(reg.host, patterns, timeoutMs + 60000);

        // 记录当前活动 tab，结束后可恢复
        if (visible) {
            const [cur] = await chrome.tabs.query({ active: true, currentWindow: true });
            if (cur) previousActiveTabId = cur.id;
        }

        // waitForRequest 模式不需要"等页面稳定"（那会白等最多 20s）：
        // bridge 从 document_start 就在缓冲，晚点 flush 也不会漏掉首屏请求。
        const tab = await navigateToUrl(data.url, visible, { waitForStable: !waitForRequest });
        targetTabId = tab.id;

        const collected = [];
        const seen = new Set();
        const take = (batch) => {
            for (const item of batch) {
                if (!item || !urlMatchesPatterns(item.url || '', patterns)) continue;
                const body = typeof item.body === 'string' ? item.body : '';
                const key = `${item.url}|${item.ts}|${body.length}`;
                if (seen.has(key)) continue;
                seen.add(key);
                if (collected.length >= maxCaptures) continue;
                collected.push(item);
            }
        };

        // 首屏捕获
        take(await flushCaptures(targetTabId));

        if (waitForRequest) {
            // 等到"命中目标的请求"出现或超时；命中后再多收一小段，
            // 因为同一屏的数据通常是一簇 RPC 一起发出的（如图表 + 表格）。
            const deadline = Date.now() + timeoutMs;
            while (Date.now() < deadline && collected.length === 0) {
                await sleep(400);
                take(await flushCaptures(targetTabId));
            }
            if (collected.length > 0) {
                const settleMs = Number.isInteger(params.settleMs) ? params.settleMs : 1200;
                const settleDeadline = Date.now() + settleMs;
                while (Date.now() < settleDeadline) {
                    await sleep(300);
                    take(await flushCaptures(targetTabId));
                }
            }
        } else {
            for (let i = 0; i < scrollRounds && collected.length < maxCaptures; i++) {
                await scrollPage(targetTabId, 0.95); // 滚到接近底部触发下一页
                await sleep(scrollDelayMs);
                take(await flushCaptures(targetTabId));
            }
        }

        const items = collected.map((item) => shapeCapture(item, includeBodies, maxBodyBytes));
        let interceptedTitle = '';
        try {
            const capturedTab = await chrome.tabs.get(targetTabId);
            interceptedTitle = capturedTab.title || '';
        } catch (_) {}
        logger.log('grab', 'info', `网页数据拦截：${interceptedTitle || data.url}（${items.length} 条响应）`, {
            action: 'intercept',
            url: data.url,
            title: interceptedTitle,
            patterns,
            count: items.length
        });
        logger.log('intercept', 'info', 'intercept 完成', { url: data.url, count: items.length, patterns });

        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'intercept',
            success: true,
            result: {
                url: data.url,
                timestamp: new Date().toISOString(),
                patterns,
                matched: items.length,
                items
            }
        });
    } catch (error) {
        logger.error('intercept', 'intercept 失败', { error: error.message });
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'intercept',
            success: false,
            error: error.message
        });
    } finally {
        if (targetTabId !== null && (data.closeTab !== false)) {
            try { await chrome.tabs.remove(targetTabId); } catch (_) {}
        }
        if (previousActiveTabId !== null) {
            try { await chrome.tabs.update(previousActiveTabId, { active: true }); } catch (_) {}
        }
        if (scriptId && params.unregisterAfter === true) {
            await unregisterInterceptScripts(scriptId);
        }
        await clearInterceptPatterns(interceptHost);
    }
}

// ===== uiAction 命令：在真实页面里操作一下（点击/输入/选择）=====
// 用途：搜索引擎后台的报表并非都能用深链表达（日期选择器、维度 tab、
// 表格"加载更多"）。深链优先，只有深链拿不到时才用这个。
//
// params:
//   action        click | type | select | scroll（默认 click）
//   selector      CSS 选择器（与 text 二选一或组合）
//   text          按可见文字匹配元素（click 用）
//   value         type/select 的值；scroll 时为像素数
//   waitForRequest 操作后是否等待某个请求出现
//   urlIncludes   等待时只认 URL 含该子串的响应（可省略 = 任意）
//   timeoutMs     等元素/等请求的超时（默认 20000）
// 刻意不做：任意 JS 执行、坐标点击、上传文件。保持最小可审计面。
async function handleUiActionCommand(data) {
    let targetTabId = null;
    let previousActiveTabId = null;
    let scriptId = null;
    let interceptHost = null;
    const params = data.params || {};
    const action = String(params.action || 'click');
    const selector = typeof params.selector === 'string' ? params.selector : '';
    const text = typeof params.text === 'string' ? params.text : '';
    const value = params.value == null ? '' : String(params.value);
    const patterns = Array.isArray(params.patterns)
        ? params.patterns.filter((p) => typeof p === 'string' && p !== '')
        : (typeof params.urlIncludes === 'string' && params.urlIncludes !== '' ? [params.urlIncludes] : []);
    const waitForRequest = params.waitForRequest === true;
    const timeoutMs = Number.isInteger(params.timeoutMs) ? params.timeoutMs : 20000;
    const maxCaptures = Number.isInteger(params.maxCaptures) ? params.maxCaptures : 20;
    const includeBodies = params.includeBodies !== false;
    const maxBodyBytes = Number.isInteger(params.maxBodyBytes) ? params.maxBodyBytes : 262144;
    const visible = data.visible === true;

    try {
        if (!data.url) throw new Error('uiAction: URL 不能为空');
        if (!selector && !text) throw new Error('uiAction: selector 或 text 至少给一个');

        if (waitForRequest) {
            const reg = await ensureInterceptScriptsRegistered(data.url, { exactHost: params.exactHost !== false });
            scriptId = reg.scriptId;
            interceptHost = reg.host;
            await setInterceptPatterns(reg.host, patterns, timeoutMs + 60000);
        }

        if (visible) {
            const [cur] = await chrome.tabs.query({ active: true, currentWindow: true });
            if (cur) previousActiveTabId = cur.id;
        }

        const tab = await navigateToUrl(data.url, visible, { waitForStable: false });
        targetTabId = tab.id;

        // 等目标元素出现（SPA 渲染需要时间），不出现就明确失败，不硬点。
        const presentDeadline = Date.now() + timeoutMs;
        let present = false;
        while (Date.now() < presentDeadline) {
            try {
                const [{ result } = {}] = await chrome.scripting.executeScript({
                    target: { tabId: targetTabId },
                    func: (sel, txt) => {
                        if (sel && document.querySelector(sel)) return true;
                        if (!txt) return false;
                        const nodes = Array.from(document.querySelectorAll(
                            'a,button,[role="button"],[role="menuitem"],[role="tab"],[role="option"],input,select'
                        ));
                        const target = txt.replace(/\s+/g, ' ').trim().toLowerCase();
                        return nodes.some((n) =>
                            (n.innerText || n.value || '').replace(/\s+/g, ' ').trim().toLowerCase().includes(target));
                    },
                    args: [selector, text]
                });
                if (result) { present = true; break; }
            } catch (_) {
                // 页面还在导航/重渲染时 executeScript 会抛错，重试即可。
            }
            await sleep(300);
        }
        if (!present) {
            throw new Error(`uiAction: 元素未出现 (selector=${selector || '-'} text=${text || '-'})`);
        }

        const [{ result: acted } = {}] = await chrome.scripting.executeScript({
            target: { tabId: targetTabId },
            func: (spec) => {
                const norm = (s) => (s || '').replace(/\s+/g, ' ').trim().toLowerCase();
                let el = spec.selector ? document.querySelector(spec.selector) : null;
                if (!el && spec.text) {
                    const nodes = Array.from(document.querySelectorAll(
                        'a,button,[role="button"],[role="menuitem"],[role="tab"],[role="option"],input,select'
                    ));
                    el = nodes.find((n) => norm(n.innerText || n.value || '').includes(norm(spec.text))) || null;
                }
                if (!el) return { ok: false, reason: 'not_found' };

                const fire = (node, type) => node.dispatchEvent(new Event(type, { bubbles: true }));
                if (spec.action === 'click') {
                    el.scrollIntoView({ block: 'center' });
                    el.click();
                } else if (spec.action === 'type') {
                    el.focus();
                    const proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
                    const desc = Object.getOwnPropertyDescriptor(proto, 'value');
                    if (desc && desc.set) desc.set.call(el, spec.value); else el.value = spec.value;
                    fire(el, 'input');
                    fire(el, 'change');
                } else if (spec.action === 'select') {
                    el.value = spec.value;
                    fire(el, 'input');
                    fire(el, 'change');
                } else if (spec.action === 'scroll') {
                    window.scrollBy(0, Number(spec.value) || window.innerHeight);
                } else {
                    return { ok: false, reason: 'bad_action' };
                }
                return { ok: true, tag: el.tagName, text: norm(el.innerText || el.value).slice(0, 120) };
            },
            args: [{ action, selector, text, value }]
        });

        if (!acted || !acted.ok) {
            throw new Error(`uiAction 失败: ${(acted && acted.reason) || 'unknown'}`);
        }

        const items = [];
        if (waitForRequest) {
            const waitDeadline = Date.now() + timeoutMs;
            while (Date.now() < waitDeadline && items.length === 0) {
                await sleep(400);
                for (const item of await flushCaptures(targetTabId)) {
                    if (!item || !urlMatchesPatterns(item.url || '', patterns)) continue;
                    if (items.length >= maxCaptures) continue;
                    items.push(shapeCapture(item, includeBodies, maxBodyBytes));
                }
            }
            if (items.length > 0) {
                const settleMs = Number.isInteger(params.settleMs) ? params.settleMs : 1200;
                const settleDeadline = Date.now() + settleMs;
                while (Date.now() < settleDeadline) {
                    await sleep(300);
                    for (const item of await flushCaptures(targetTabId)) {
                        if (!item || !urlMatchesPatterns(item.url || '', patterns)) continue;
                        if (items.length >= maxCaptures) continue;
                        items.push(shapeCapture(item, includeBodies, maxBodyBytes));
                    }
                }
            }
        }

        logger.log('uiAction', 'info', '操作完成', { action, matched: items.length });

        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'uiAction',
            success: true,
            result: {
                url: data.url,
                timestamp: new Date().toISOString(),
                action,
                matched: items.length,
                items
            }
        });
    } catch (error) {
        logger.error('uiAction', 'uiAction 失败', { error: error.message });
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'uiAction',
            success: false,
            error: error.message
        });
    } finally {
        if (targetTabId !== null && (data.closeTab !== false)) {
            try { await chrome.tabs.remove(targetTabId); } catch (_) {}
        }
        if (previousActiveTabId !== null) {
            try { await chrome.tabs.update(previousActiveTabId, { active: true }); } catch (_) {}
        }
        if (scriptId && params.unregisterAfter !== false) {
            await unregisterInterceptScripts(scriptId);
        }
        await clearInterceptPatterns(interceptHost);
    }
}

// youtubeMetadataPageScript 在页面 MAIN world 中读取 ytInitialPlayerResponse 的
// 轻量元信息（不直接 fetch timedtext，避免 Web 端 POT token 风控返回空文本）。
function youtubeMetadataPageScript() {
    const extractJsonAfter = (text, marker) => {
        const idx = text.indexOf(marker);
        if (idx < 0) return null;
        const start = text.indexOf('{', idx + marker.length);
        if (start < 0) return null;
        let depth = 0;
        let inStr = false;
        let esc = false;
        for (let i = start; i < text.length; i++) {
            const ch = text[i];
            if (inStr) {
                if (esc) esc = false;
                else if (ch === '\\') esc = true;
                else if (ch === '"') inStr = false;
                continue;
            }
            if (ch === '"') inStr = true;
            else if (ch === '{') depth++;
            else if (ch === '}') {
                depth--;
                if (depth === 0) {
                    try { return JSON.parse(text.slice(start, i + 1)); } catch (_) { return null; }
                }
            }
        }
        return null;
    };

    const currentVideoId = (() => {
        try {
            const u = new URL(window.location.href);
            if (u.pathname === '/watch') return u.searchParams.get('v') || '';
            for (const prefix of ['/shorts/', '/live/', '/embed/']) {
                if (u.pathname.startsWith(prefix)) {
                    return u.pathname.slice(prefix.length).split('/')[0] || '';
                }
            }
        } catch (_) {}
        return '';
    })();

    let pr = window.ytInitialPlayerResponse || null;
    if (pr && currentVideoId && pr.videoDetails?.videoId && pr.videoDetails.videoId !== currentVideoId) {
        pr = null;
    }
    if (!pr) {
        for (const s of document.scripts) {
            const txt = s.textContent || '';
            if (txt.includes('ytInitialPlayerResponse')) {
                const candidate = extractJsonAfter(txt, 'ytInitialPlayerResponse');
                if (candidate && (!currentVideoId || !candidate.videoDetails?.videoId || candidate.videoDetails.videoId === currentVideoId)) {
                    pr = candidate;
                    break;
                }
            }
        }
    }

    const vd = pr?.videoDetails || {};
    const tracks = Array.isArray(pr?.captions?.playerCaptionsTracklistRenderer?.captionTracks)
        ? pr.captions.playerCaptionsTracklistRenderer.captionTracks
        : [];
    const captionTracks = tracks.map((t) => ({
        languageCode: t?.languageCode || '',
        kind: t?.kind || ''
    }));
    const captionLanguages = tracks
        .map((t) => {
            const code = (t?.languageCode || '').trim();
            if (!code) return '';
            return t?.kind === 'asr' ? `${code} (auto)` : code;
        })
        .filter(Boolean);

    return {
        hasPlayerResponse: Boolean(pr && (vd.videoId || vd.title)),
        videoId: vd.videoId || currentVideoId || '',
        title: vd.title || document.title || '',
        author: vd.author || '',
        channelId: vd.channelId || '',
        shortDescription: vd.shortDescription || '',
        lengthSeconds: vd.lengthSeconds || '',
        hasCaptions: tracks.length > 0,
        captionLanguages,
        captionTracks
    };
}

// ensureDefuddleBundleInjected 在目标标签页默认 ISOLATED world 注入 defuddle bundle
//（ISOLATED world 不受 YouTube 页面 Trusted Types CSP 限制）。
async function ensureDefuddleBundleInjected(tabId) {
    const [{ result: ready } = {}] = await chrome.scripting.executeScript({
        target: { tabId },
        func: () => typeof window.__defuddleExtractAsync === 'function'
    });
    if (!ready) {
        await chrome.scripting.executeScript({
            target: { tabId },
            files: ['lib/defuddle.bundle.js']
        });
    }
}

// extractYouTubeTranscript 在指定标签页读取 YouTube 视频信息与字幕：
// 1. 通过 Defuddle 的异步 YoutubeExtractor（InnerTube iOS/Android/Web + DOM 面板兜底）获取字幕；
// 2. 通过 MAIN world 读取 ytInitialPlayerResponse 补齐完整简介、时长、频道 ID 与字幕轨道元信息。
async function extractYouTubeTranscript(tabId) {
    let defuddleData = null;
    try {
        await ensureDefuddleBundleInjected(tabId);
        const [{ result } = {}] = await chrome.scripting.executeScript({
            target: { tabId },
            func: async () => {
                if (typeof window.__defuddleExtractAsync !== 'function') return null;
                const d = await window.__defuddleExtractAsync({
                    url: window.location.href,
                    markdown: false
                });
                return {
                    title: (d?.title || '').trim(),
                    author: (d?.author || '').trim(),
                    description: (d?.description || '').trim(),
                    language: (d?.variables?.language || d?.language || '').trim(),
                    transcript: (d?.variables?.transcript || '').trim()
                };
            }
        });
        defuddleData = result || null;
    } catch (err) {
        logger.log('youtube', 'warn', 'Defuddle 异步字幕提取失败，回退基础元信息', { error: err?.message || String(err) });
    }

    let meta = null;
    try {
        const [{ result } = {}] = await chrome.scripting.executeScript({
            target: { tabId },
            world: 'MAIN',
            func: youtubeMetadataPageScript,
        });
        meta = result || null;
    } catch (err) {
        logger.log('youtube', 'warn', '读取 ytInitialPlayerResponse 失败', { error: err?.message || String(err) });
    }

    if (!defuddleData && !meta) return null;

    const transcript = (defuddleData?.transcript || '').trim();
    const languageCode = (defuddleData?.language || '').trim();
    const tracks = Array.isArray(meta?.captionTracks) ? meta.captionTracks : [];
    const matchedTrack = languageCode
        ? tracks.find((t) => (t.languageCode || '').toLowerCase() === languageCode.toLowerCase())
            || tracks.find((t) => (t.languageCode || '').toLowerCase().startsWith(languageCode.toLowerCase().split('-')[0]))
        : tracks[0];

    const shortDescription = (meta?.shortDescription || '').length >= (defuddleData?.description || '').length
        ? (meta?.shortDescription || '')
        : (defuddleData?.description || '');

    let captionStatus = 'unverified';
    if (transcript) {
        captionStatus = 'available';
    } else if (meta?.hasPlayerResponse && !meta?.hasCaptions) {
        captionStatus = 'unavailable';
    }

    return {
        videoId: meta?.videoId || '',
        title: meta?.title || defuddleData?.title || '',
        author: meta?.author || defuddleData?.author || '',
        channelId: meta?.channelId || '',
        shortDescription,
        lengthSeconds: meta?.lengthSeconds || '',
        transcript,
        languageCode: languageCode || matchedTrack?.languageCode || '',
        captionKind: matchedTrack?.kind || '',
        captionLanguages: Array.isArray(meta?.captionLanguages) ? meta.captionLanguages : [],
        captionStatus,
        hasCaptions: Boolean(meta?.hasCaptions || transcript)
    };
}

// ===== runPageScript 命令：白名单页面脚本 =====
// 设计见 docs/browser-executor-plan.md §4.1。
// 只允许执行内置、静态的脚本，绝不接受任意 JS 字符串；脚本名走 name，
// 参数走结构化 args（禁止拼接进脚本体）。world:MAIN 才能读到页面 window 变量。
//
// 重要(MV3 陷阱)：executeScript 的 func 会被序列化后注入，访问不到
// service worker 侧的闭包/外部变量，因此白名单必须内联在函数体里用静态
// switch 分发。新增白名单脚本请直接加 case。
async function handleRunPageScriptCommand(data) {
    let targetTabId = null;
    try {
        if (!data.url) throw new Error('runPageScript: URL 不能为空');
        const scriptName = (data.params && data.params.script) || data.script;
        if (!scriptName) throw new Error('runPageScript: 缺少 script 名称');
        const scriptParams = (data.params && data.params.params) || {};
        logger.log('runPageScript', 'info', '开始执行白名单脚本', { url: data.url, script: scriptName });

        const fastInitialState = scriptName === 'xiaohongshu.userNotesInitialState' || scriptName === 'xiaohongshu.initialState';
        const tab = await navigateToUrl(data.url, data.visible === true, { waitForStable: !fastInitialState });
        targetTabId = tab.id;

        // 文字稿提取较长且要被弹窗复用，单独走 extractYouTubeTranscript。
        let result;
        if (scriptName === 'youtube.extractTranscript') {
            result = await extractYouTubeTranscript(targetTabId);
        } else {
            const [{ result: injected } = {}] = await chrome.scripting.executeScript({
                target: { tabId: targetTabId },
                world: 'MAIN',
                // 注意：func 被序列化注入，访问不到外部闭包；白名单必须内联在函数体内。
                func: async (name, params) => {
                    switch (name) {
                        case 'youtube.initialPlayerResponse':
                            return window.ytInitialPlayerResponse ?? null;
                        case 'youtube.resolveChannel': {
                        let channelId = document.querySelector('meta[itemprop="channelId"]')?.getAttribute('content') || '';
                        const title = window.ytInitialData?.metadata?.channelMetadataRenderer?.title
                            || document.querySelector('meta[property="og:title"]')?.getAttribute('content')
                            || document.title
                            || '';
                        if (!channelId) {
                            channelId = window.ytInitialData?.metadata?.channelMetadataRenderer?.externalId || '';
                        }
                        if (!channelId) {
                            const canonical = document.querySelector('link[rel="canonical"]')?.getAttribute('href') || '';
                            const m = canonical.match(/\/channel\/(UC[a-zA-Z0-9_-]{22})/);
                            if (m) channelId = m[1];
                        }
                        if (!channelId) {
                            for (const s of document.scripts) {
                                const m = (s.textContent || '').match(/"(?:externalId|channelId)"\s*:\s*"(UC[a-zA-Z0-9_-]{22})"/);
                                if (m) { channelId = m[1]; break; }
                            }
                        }
                        return {
                            channelId,
                            title,
                            rssUrl: channelId ? `https://www.youtube.com/feeds/videos.xml?channel_id=${channelId}` : ''
                        };
                    }
                    case 'bilibili.initialState':
                        return window.__INITIAL_STATE__ ?? null;
                    case 'xiaohongshu.initialState': {
                        // 小红书笔记详情走 SSR：数据在 window.__INITIAL_STATE__.note.noteDetailMap。
                        // 页面水合可能稍晚，轮询一小会儿；拿到非空 map 立刻返回。
                        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
                        for (let i = 0; i < 20; i++) {
                            try {
                                const detail = window.__INITIAL_STATE__?.note?.noteDetailMap;
                                if (detail && typeof detail === 'object' && Object.keys(detail).length > 0) {
                                    return detail;
                                }
                            } catch (_) {}
                            await sleep(150);
                        }
                        try {
                            return window.__INITIAL_STATE__?.note?.noteDetailMap ?? null;
                        } catch (_) {
                            return null;
                        }
                    }
                    case 'xiaohongshu.userNotesInitialState': {
                        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
                        const findInitialStateScript = () => {
                            for (const script of document.scripts) {
                                const text = script.textContent || '';
                                if (text.includes('window.__INITIAL_STATE__')) return text;
                            }
                            return '';
                        };
                        const extractAssignedObject = (text) => {
                            const marker = 'window.__INITIAL_STATE__';
                            const markerIndex = text.indexOf(marker);
                            if (markerIndex < 0) return '';
                            const start = text.indexOf('{', markerIndex);
                            if (start < 0) return '';
                            let depth = 0;
                            let inString = false;
                            let escaped = false;
                            for (let i = start; i < text.length; i++) {
                                const ch = text[i];
                                if (inString) {
                                    if (escaped) {
                                        escaped = false;
                                    } else if (ch === '\\') {
                                        escaped = true;
                                    } else if (ch === '"') {
                                        inString = false;
                                    }
                                    continue;
                                }
                                if (ch === '"') {
                                    inString = true;
                                } else if (ch === '{') {
                                    depth++;
                                } else if (ch === '}') {
                                    depth--;
                                    if (depth === 0) return text.slice(start, i + 1);
                                }
                            }
                            return '';
                        };
                        const notesFromScript = () => {
                            const scriptText = findInitialStateScript();
                            const objectText = extractAssignedObject(scriptText);
                            if (!objectText) return { notes: [], source: 'script', scriptFound: !!scriptText, parseError: 'initial state object not found' };
                            try {
                                const undefinedCount = (objectText.match(/\bundefined\b/g) || []).length;
                                const normalized = objectText.replace(/\bundefined\b/g, 'null');
                                const parsed = JSON.parse(normalized);
                                return { notes: parsed?.user?.notes ?? [], source: 'script', scriptFound: true, undefinedCount };
                            } catch (e) {
                                return { notes: [], source: 'script', scriptFound: true, parseError: String((e && e.message) || e), prefix: objectText.slice(0, 200) };
                            }
                        };
                        for (let i = 0; i < 20; i++) {
                            const st = window.__INITIAL_STATE__;
                            try {
                                const notes = st?.user?.notes;
                                if (Array.isArray(notes) && notes.length > 0) {
                                    return { notes, __debug: { source: 'window', href: location.href, userKeys: Object.keys(st?.user || {}) } };
                                }
                            } catch (_) {}
                            const fromScript = notesFromScript();
                            if (Array.isArray(fromScript.notes) && fromScript.notes.length > 0) {
                                return { notes: fromScript.notes, __debug: { source: fromScript.source, href: location.href, scriptFound: fromScript.scriptFound, undefinedCount: fromScript.undefinedCount } };
                            }
                            await sleep(250);
                        }
                        const fromScript = notesFromScript();
                        return { notes: fromScript.notes, __debug: { source: fromScript.source, href: location.href, hasInitialState: !!window.__INITIAL_STATE__, userKeys: Object.keys(window.__INITIAL_STATE__?.user || {}), scriptFound: fromScript.scriptFound, parseError: fromScript.parseError, prefix: fromScript.prefix } };
                    }
                    case 'xiaohongshu.searchNotes': {
                        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
                        const rounds = Math.min(Math.max(Number(params?.scrollRounds) || 3, 0), 10);
                        const limit = Math.min(Math.max(Number(params?.limit) || 40, 1), 120);
                        const wantLatest = params?.sort === 'latest';
                        const collectedById = new Map();
                        const stateItems = [];
                        const seenStateId = new Set();

                        const extractNoteId = (href) => {
                            if (!href) return '';
                            const m = href.match(/\/(?:explore|search_result|discovery\/item)\/([0-9a-zA-Z]{16,32})/);
                            return m ? m[1] : '';
                        };

                        const collectFromState = () => {
                            try {
                                const st = window.__INITIAL_STATE__;
                                const rawFeeds = st?.search?.feeds?._rawValue || st?.search?.feeds?.value || st?.search?.feeds || st?.search?.notes || [];
                                if (Array.isArray(rawFeeds)) {
                                    for (const item of rawFeeds) {
                                        if (!item || typeof item !== 'object') continue;
                                        const card = item.noteCard || item.note_card || item;
                                        const id = String(item.id || card.noteId || card.note_id || card.id || '').trim();
                                        if (!id || seenStateId.has(id)) continue;
                                        seenStateId.add(id);
                                        stateItems.push(item);
                                    }
                                }
                            } catch (_) {}
                        };

                        const collectFromDom = () => {
                            const anchors = document.querySelectorAll('a[href*="/search_result/"], a[href*="/explore/"], a[href*="/discovery/item/"]');
                            for (const a of anchors) {
                                try {
                                    const rawHref = a.getAttribute('href') || '';
                                    const fullUrl = new URL(rawHref, location.origin).href;
                                    const id = extractNoteId(fullUrl);
                                    if (!id) continue;
                                    const parsed = new URL(fullUrl);
                                    const token = parsed.searchParams.get('xsec_token') || '';
                                    const source = parsed.searchParams.get('xsec_source') || 'pc_search';
                                    const exploreUrl = token
                                        ? `https://www.xiaohongshu.com/explore/${id}?xsec_token=${encodeURIComponent(token)}&xsec_source=${encodeURIComponent(source)}`
                                        : `https://www.xiaohongshu.com/explore/${id}`;

                                    const card = a.closest('section, .note-item, [class*="note-item"], [class*="feed-card"], article') || a.parentElement;
                                    const titleEl = card?.querySelector('.title, a.title, [class*="title"], span[class*="title"]');
                                    const authorEl = card?.querySelector('.author-wrapper .name, .author .name, [class*="author"] .name, [class*="nickname"]');
                                    const likeEl = card?.querySelector('.like-wrapper .count, [class*="like"] .count, .count');
                                    const imgEl = card?.querySelector('img[src]');

                                    const title = (titleEl?.textContent || a.textContent || imgEl?.getAttribute('alt') || '').trim();
                                    const author = (authorEl?.textContent || '').trim();
                                    const likedCount = (likeEl?.textContent || '').trim();
                                    const cover = imgEl?.getAttribute('src') || '';

                                    const prev = collectedById.get(id);
                                    if (!prev || (!prev.xsec_token && token) || (!prev.title && title)) {
                                        collectedById.set(id, {
                                            id,
                                            url: exploreUrl,
                                            xsec_token: token || prev?.xsec_token || '',
                                            title: title || prev?.title || '',
                                            author: author || prev?.author || '',
                                            liked_count: likedCount || prev?.liked_count || '',
                                            cover: cover || prev?.cover || ''
                                        });
                                    }
                                } catch (_) {}
                            }
                        };

                        // 默认搜索页按"综合"排序，同一关键词每次拿到的都是同一批置顶旧笔记。
                        // 尝试点击"最新"标签，让每轮拿到新的内容；找不到就保持原排序。
                        const findLatestTab = () => {
                            const nodes = document.querySelectorAll('span, div, button, a, li');
                            for (const el of nodes) {
                                if (el.children && el.children.length > 0) continue;
                                const text = (el.textContent || '').trim();
                                if (text !== '最新' && text !== '最新笔记' && text !== '最新发布') continue;
                                const parentText = el.parentElement?.textContent || '';
                                if (!/综合|最热|筛选|排序/.test(parentText)) continue;
                                return el;
                            }
                            return null;
                        };
                        let clickedLatest = false;

                        for (let i = 0; i < 24; i++) {
                            collectFromState();
                            collectFromDom();
                            if (wantLatest && !clickedLatest) {
                                const tab = findLatestTab();
                                if (tab) {
                                    try {
                                        tab.click();
                                        clickedLatest = true;
                                        stateItems.length = 0;
                                        seenStateId.clear();
                                        collectedById.clear();
                                        await sleep(1800);
                                        continue;
                                    } catch (_) {}
                                }
                            }
                            if (stateItems.length > 0 || collectedById.size > 0) break;
                            await sleep(250);
                        }

                        let stagnantRounds = 0;
                        for (let r = 0; r < rounds && stateItems.length < limit; r++) {
                            const before = stateItems.length + collectedById.size;
                            try {
                                window.scrollTo(0, document.body.scrollHeight || document.documentElement.scrollHeight || 0);
                            } catch (_) {
                                window.scrollBy(0, Math.max(window.innerHeight * 0.9, 700));
                            }
                            await sleep(1100);
                            collectFromState();
                            collectFromDom();
                            if (stateItems.length + collectedById.size <= before) {
                                stagnantRounds++;
                                if (stagnantRounds >= 2) break;
                            } else {
                                stagnantRounds = 0;
                            }
                        }

                        return {
                            notes: stateItems.slice(0, limit),
                            domNotes: Array.from(collectedById.values()).slice(0, limit),
                            __debug: {
                                href: location.href,
                                stateCount: stateItems.length,
                                domCount: collectedById.size,
                                clickedLatest
                            }
                        };
                    }
                    case 'page.extractJsonLd': {
                        const items = [];
                        document.querySelectorAll('script[type="application/ld+json"]').forEach((s) => {
                            try { items.push(JSON.parse(s.textContent)); } catch (_) {}
                        });
                        return { items };
                    }
                    case 'page.readMeta': {
                        const meta = {};
                        document.querySelectorAll('meta[property], meta[name]').forEach((m) => {
                            const k = m.getAttribute('property') || m.getAttribute('name');
                            if (k && !(k in meta)) meta[k] = m.getAttribute('content');
                        });
                        return meta;
                    }
                    default:
                        return { __error: 'script not allowed: ' + name };
                }
                },
                args: [scriptName, scriptParams]
            });
            result = injected;
        }

        if (result && result.__error) throw new Error(result.__error);

        // 对象走 result.json；其余(数组/标量/null)序列化进 result.text。
        const isPlainObject = result !== null && typeof result === 'object' && !Array.isArray(result);
        const pageResult = isPlainObject
            ? { url: data.url, timestamp: new Date().toISOString(), json: result }
            : { url: data.url, timestamp: new Date().toISOString(), text: JSON.stringify(result ?? null) };

        if (scriptName === 'xiaohongshu.userNotesInitialState') {
            const groups = Array.isArray(result?.notes) ? result.notes : [];
            const sample = [];
            for (const group of groups) {
                const items = Array.isArray(group) ? group : [group];
                for (const item of items) {
                    if (!item || sample.length >= 3) break;
                    const card = item.noteCard || item.note_card || item;
                    sample.push({
                        id: item.id || card.noteId || card.note_id || card.id || '',
                        title: card.displayTitle || card.display_title || card.title || '',
                        type: card.type || '',
                        xsecToken: item.xsecToken || item.xsec_token || card.xsecToken || card.xsec_token || '',
                        author: card.user?.nickName || card.user?.nickname || card.user?.nick_name || '',
                        likedCount: card.interactInfo?.likedCount || card.interact_info?.liked_count || ''
                    });
                }
                if (sample.length >= 3) break;
            }
            logger.log('runPageScript', 'info', 'xiaohongshu.userNotesInitialState 结果', {
                groupCount: groups.length,
                firstGroupCount: Array.isArray(groups[0]) ? groups[0].length : (groups[0] ? 1 : 0),
                totalSampled: sample.length,
                sample,
                debug: result?.__debug
            });
        }

        logger.log('runPageScript', 'info', 'runPageScript 完成', {
            url: data.url,
            script: scriptName,
            hasResult: result != null,
            resultType: Array.isArray(result) ? 'array' : (result == null ? 'null' : typeof result)
        });
        logger.log('grab', 'info', `网页脚本抓取：${data.url}（${scriptName}）`, {
            action: 'runPageScript',
            url: data.url,
            script: scriptName,
            hasResult: result != null
        });
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'runPageScript',
            success: true,
            result: pageResult
        });
    } catch (error) {
        logger.error('runPageScript', 'runPageScript 失败', { error: error.message });
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'runPageScript',
            success: false,
            error: error.message
        });
    } finally {
        if (targetTabId !== null && data.closeTab !== false) {
            try { await chrome.tabs.remove(targetTabId); } catch (_) {}
        }
    }
}

// ===== fetchInPage 命令：用页面上下文发 fetch（带登录态）=====
// 设计见 docs/browser-executor-plan.md §4.2。
// 在 MAIN world 里 fetch，同源、共享页面 Cookie/Origin，更接近真实请求；
// 但不万能——credentials/CORS/CSRF/动态 header 仍需调用方按站点显式处理。
//
// params:
//   requestUrl  实际请求地址(可与打开的 url 不同；省略时用 data.url)
//   method/headers/body/credentials  透传给 fetch 的选项
async function handleFetchInPageCommand(data) {
    let targetTabId = null;
    try {
        if (!data.url) throw new Error('fetchInPage: URL 不能为空');
        const p = data.params || {};
        const requestUrl = p.requestUrl || data.url;
        const fetchOpts = {
            method: p.method || 'GET',
            credentials: p.credentials || 'include'
        };
        if (p.headers && typeof p.headers === 'object') fetchOpts.headers = p.headers;
        if (p.body != null) fetchOpts.body = p.body;
        logger.log('fetchInPage', 'info', '开始页面内 fetch', { page: data.url, requestUrl, method: fetchOpts.method });

        const tab = await navigateToUrl(data.url, data.visible === true);
        targetTabId = tab.id;

        const [{ result } = {}] = await chrome.scripting.executeScript({
            target: { tabId: targetTabId },
            world: 'MAIN',
            func: async (target, opts) => {
                try {
                    const resp = await fetch(target, opts);
                    const body = await resp.text();
                    return { ok: true, status: resp.status, body };
                } catch (e) {
                    return { ok: false, error: String((e && e.message) || e) };
                }
            },
            args: [requestUrl, fetchOpts]
        });

        if (!result) throw new Error('fetchInPage: 页面内执行无返回');
        if (!result.ok) throw new Error('fetchInPage 请求失败: ' + result.error);

        logger.log('fetchInPage', 'info', 'fetchInPage 完成', {
            page: data.url,
            requestUrl,
            method: fetchOpts.method,
            status: result.status,
            len: result.body ? result.body.length : 0
        });
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'fetchInPage',
            success: true,
            result: {
                url: requestUrl,
                timestamp: new Date().toISOString(),
                text: result.body || '',
                json: { status: result.status }
            }
        });
    } catch (error) {
        logger.error('fetchInPage', 'fetchInPage 失败', { error: error.message });
        websocketManager.sendMessage({
            type: 'response',
            message_id: data.message_id,
            command: 'fetchInPage',
            success: false,
            error: error.message
        });
    } finally {
        if (targetTabId !== null && data.closeTab !== false) {
            try { await chrome.tabs.remove(targetTabId); } catch (_) {}
        }
    }
}

// 导航到指定URL
// 返回创建的 tab 对象，调用方可直接用 tab.id 提取内容
// active: 是否激活新标签页。现有命令不传 -> 保持旧行为(true)；
//         新命令(intercept 等)默认后台加载，避免抢用户焦点(见 plan §4.4)。
async function navigateToUrl(url, active = true, options = {}) {
    return new Promise((resolve, reject) => {
        try {
            chrome.tabs.create({ url, active }, (tab) => {
                if (chrome.runtime.lastError) {
                    reject(new Error(chrome.runtime.lastError.message));
                    return;
                }

                const listener = async (updatedTabId, changeInfo) => {
                    if (updatedTabId === tab.id && changeInfo.status === 'complete') {
                        chrome.tabs.onUpdated.removeListener(listener);
                        if (options.waitForStable === false) {
                            resolve(tab);
                            return;
                        }
                        // 页面框架加载完成，再等待内容稳定
                        try {
                            await waitForPageStable(tab.id);
                            resolve(tab);
                        } catch (e) {
                            resolve(tab); // 即使等待失败也继续
                        }
                    }
                };

                chrome.tabs.onUpdated.addListener(listener);

                // 30秒超时兜底
                setTimeout(() => {
                    chrome.tabs.onUpdated.removeListener(listener);
                    resolve(tab);
                }, 30000);
            });
        } catch (error) {
            reject(error);
        }
    });
}

// 等待页面内容稳定
// 通过轮询页面文本长度 + 滚动触发懒加载，直到内容连续稳定
async function waitForPageStable(tabId, maxWaitMs = 20000) {
    const checkInterval = 1500;
    const stableThreshold = 2; // 连续2次稳定
    const minContentLength = 100;
    const lengthTolerance = 50;

    let lastLength = 0;
    let stableCount = 0;
    let elapsed = 0;
    const scrollPositions = [0.3, 0.6, 0.9, 0.0]; // 30%, 60%, 90%, 回到顶部
    let scrollIndex = 0;

    return new Promise((resolve) => {
        const timer = setInterval(async () => {
            elapsed += checkInterval;

            // 滚动页面触发懒加载
            if (scrollIndex < scrollPositions.length) {
                await scrollPage(tabId, scrollPositions[scrollIndex]);
                scrollIndex++;
            }

            // 获取页面文本长度
            const currentLength = await getPageTextLength(tabId);
            const lengthDiff = Math.abs(currentLength - lastLength);

            if (lengthDiff < lengthTolerance && currentLength >= minContentLength) {
                stableCount++;
                logger.log('background', 'debug', '页面内容稳定', {
                    tabId, currentLength, lastLength, diff: lengthDiff, stableCount, elapsed
                });
                if (stableCount >= stableThreshold) {
                    clearInterval(timer);
                    resolve({ length: currentLength, elapsed });
                }
            } else {
                if (currentLength > 0) {
                    logger.log('background', 'debug', '页面内容变化', {
                        tabId, lastLength, currentLength, diff: lengthDiff, elapsed
                    });
                }
                stableCount = 0;
            }
            lastLength = currentLength;

            // 超时
            if (elapsed >= maxWaitMs) {
                clearInterval(timer);
                logger.log('background', 'warn', '页面加载超时', { tabId, length: currentLength, elapsed });
                resolve({ length: currentLength, elapsed });
            }
        }, checkInterval);
    });
}

// 滚动页面到指定位置（触发懒加载）
function scrollPage(tabId, ratio) {
    return new Promise((resolve) => {
        chrome.scripting.executeScript({
            target: { tabId },
            func: (scrollRatio) => {
                const scrollTo = scrollRatio * (document.body.scrollHeight || document.documentElement.scrollHeight);
                window.scrollTo({ top: scrollTo, behavior: 'smooth' });
            },
            args: [ratio]
        }, () => resolve());
    });
}

// 获取页面文本内容长度
function getPageTextLength(tabId) {
    return new Promise((resolve) => {
        chrome.scripting.executeScript({
            target: { tabId },
            func: () => {
                const body = document.body;
                if (!body) return 0;
                const text = body.innerText || body.textContent || '';
                return text.trim().length;
            }
        }, (results) => {
            if (results && results[0] && typeof results[0].result === 'number') {
                resolve(results[0].result);
            } else {
                resolve(0);
            }
        });
    });
}

// 截图指定标签页
// tabId: 可选，不传则取当前活动标签页
async function captureCurrentTab(options = {}, tabId = null) {
    try {
        let targetTab = null;
        if (tabId) {
            targetTab = await chrome.tabs.get(tabId);
        } else {
            const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
            targetTab = tab;
        }
        if (!targetTab) {
            throw new Error('无法获取当前标签页');
        }

        // 获取图片格式、质量和全页面截图设置
        const { imageFormat, imageQuality } = await new Promise(resolve => {
            chrome.storage.sync.get(['imageFormat', 'imageQuality'], (result) => {
                resolve({
                    imageFormat: result.imageFormat || 'png',
                    imageQuality: result.imageQuality || 90,
                });
            });
        });

        // 合并配置和传入的选项
        const captureOptions = {
            fullPage: options.fullPage,
            area: options.area || null,
            tabId: targetTab.id
        };

        const imageData = await captureManager.captureTab(captureOptions);

        const result = {
            url: targetTab.url,
            title: targetTab.title,
            timestamp: new Date().toISOString(),
            imageData,
            format: imageFormat,
            quality: imageQuality
        };
        logger.log('grab', 'info', `网页截图：${targetTab.title || targetTab.url}`, {
            action: 'capture',
            url: targetTab.url,
            title: targetTab.title,
            fullPage: captureOptions.fullPage !== false,
            area: captureOptions.area || null,
            format: imageFormat,
            quality: imageQuality
        });
        return result;
    } catch (error) {
        logger.error('capture', '截图失败', { error: error.message });
        throw error;
    }
}

// 提取指定标签页内容
// tabId: 可选，不传则取当前活动标签页
async function extractTabContent(options = {}, tabId = null) {
    try {
        let targetTabId = tabId;
        if (!targetTabId) {
            const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
            if (!tab) {
                throw new Error('无法获取当前标签页');
            }
            targetTabId = tab.id;
        }

        const content = await contentExtractor.extractContent(targetTabId, options);

        // 获取标签页最新信息
        const tab = await chrome.tabs.get(targetTabId);

        const result = {
            url: tab.url,
            title: tab.title,
            timestamp: new Date().toISOString(),
            content
        };
        const summary = summarizeExtractResult(result);
        if (summary.chars > 0) {
            logger.log('grab', 'info', `提取网页内容：${tab.title || tab.url}（${summary.chars} 字符）`, {
                action: 'extract',
                url: tab.url,
                title: tab.title,
                chars: summary.chars,
                extractor: summary.extractor || undefined
            });
        } else {
            logger.log('grab', 'warn', `网页未提取到正文：${tab.title || tab.url}`, {
                action: 'extract',
                url: tab.url,
                title: tab.title,
                chars: 0
            });
        }
        return result;
    } catch (error) {
        logger.error('extract', '内容提取失败', { error: error.message });
        throw error;
    }
}

// 提取结果摘要：用于日志记录（不写入正文，避免日志膨胀）
function summarizeExtractResult(result) {
    const content = (result && result.content) || {};
    const markdown = content.content || content.markdown || '';
    const text = typeof markdown === 'string' ? markdown : String(markdown || '');
    return {
        url: (result && result.url) || content.url || '',
        title: (result && result.title) || content.title || '',
        chars: text.length,
        extractor: content.extractor || content.source || ''
    };
}

// 初始化
init();
