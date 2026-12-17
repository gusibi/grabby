/**
 * 日志管理模块
 * 负责统一处理和存储日志信息。
 *
 * 注意：MV3 的 Service Worker 随时会被回收；所有加载了本脚本的脚本都必须
 * 共用同一个 Logger 实例（单例），并且实例启动时要从 storage 恢复已有日志，
 * 否则每次唤醒都会用一条新日志把历史记录覆盖掉。
 */

class Logger {
    constructor() {
        if (Logger._instance) return Logger._instance;
        Logger._instance = this;

        this.logs = [];
        this.maxLogs = 1000; // 最大日志条数
        this.maxDataChars = 2000; // 单条日志附加数据的最大字符数，避免撑爆 storage 配额
        this.loaded = false;
        this.writeQueue = Promise.resolve();

        // 从本地存储恢复历史日志；恢复完成前写入的日志会合并进去。
        this.ready = new Promise((resolve) => {
            try {
                chrome.storage.local.get(['captureLogs'], (result) => {
                    const stored = result && Array.isArray(result.captureLogs) ? result.captureLogs : [];
                    this.logs = stored.concat(this.logs).slice(-this.maxLogs);
                    this.loaded = true;
                    resolve();
                });
            } catch (err) {
                console.error('读取日志失败:', err);
                this.loaded = true;
                resolve();
            }
        });
    }

    /**
     * 压缩附加数据，截断超长字符串/大对象，避免单条日志过大导致存储失败
     * @param {*} value 原始数据
     * @param {number} depth 当前嵌套深度
     * @returns {*} 可安全写入 storage 的数据
     */
    compactData(value, depth = 0) {
        if (value === null || value === undefined) return null;
        if (typeof value === 'string') {
            return value.length > 300 ? value.slice(0, 300) + '…' : value;
        }
        if (typeof value === 'number' || typeof value === 'boolean') return value;
        if (typeof value !== 'object') return String(value).slice(0, 300);
        if (depth >= 3) return Array.isArray(value) ? `[${value.length} items]` : '[Object]';
        if (Array.isArray(value)) {
            const out = value.slice(0, 10).map((item) => this.compactData(item, depth + 1));
            if (value.length > 10) out.push(`…(${value.length} items)`);
            return out;
        }
        if (value instanceof Error) return value.message;
        const out = {};
        const entries = Object.entries(value);
        for (const [key, val] of entries.slice(0, 20)) {
            out[key] = this.compactData(val, depth + 1);
        }
        if (entries.length > 20) out['…'] = `(${entries.length} keys)`;
        return out;
    }

    /**
     * 添加日志
     * @param {string} module 模块名称
     * @param {string} type 日志类型 (debug, info, warn, error)
     * @param {string} message 日志消息
     * @param {Object} [data] 额外数据
     */
    log(module, type, message, data = null) {
        const logEntry = {
            timestamp: new Date().toISOString(),
            module: String(module || 'app'),
            level: type,
            message: String(message == null ? '' : message),
            data: data == null ? null : this.compactData(data)
        };

        // 添加到内存中
        this.logs.push(logEntry);

        // 如果超过最大条数，删除最旧的日志
        if (this.logs.length > this.maxLogs) {
            this.logs.splice(0, this.logs.length - this.maxLogs);
        }

        // 同时输出到控制台
        const consoleMsg = `[${logEntry.module}] ${logEntry.message}`;
        switch (type) {
            case 'error':
                console.error(consoleMsg, logEntry.data);
                break;
            case 'warn':
                console.warn(consoleMsg, logEntry.data);
                break;
            case 'info':
            default:
                console.log(consoleMsg, logEntry.data);
        }

        // 存储到本地存储
        this.saveLogs();
    }

    /**
     * 获取所有日志
     */
    getLogs() {
        return this.logs;
    }

    /**
     * 清除所有日志
     */
    clearLogs() {
        this.logs = [];
        return this.saveLogs();
    }

    /**
     * 将日志保存到本地存储。写入串行排队，等历史恢复完成后再写，
     * 避免并发 set 相互覆盖，也避免在恢复前把旧日志清空。
     */
    saveLogs() {
        this.writeQueue = this.writeQueue
            .then(() => this.ready)
            .then(() => new Promise((resolve) => {
                const snapshot = this.logs.slice();
                try {
                    chrome.storage.local.set({ 'captureLogs': snapshot }, () => {
                        if (chrome.runtime && chrome.runtime.lastError) {
                            console.error('保存日志失败:', chrome.runtime.lastError);
                        }
                        resolve();
                    });
                } catch (err) {
                    console.error('保存日志失败:', err);
                    resolve();
                }
            }));
        return this.writeQueue;
    }

    /**
     * 从本地存储加载日志（兼容旧调用）
     */
    loadLogs() {
        return this.ready;
    }

    /**
     * 错误日志快捷方法
     * @param {string} module 模块名称
     * @param {string} message 日志消息
     * @param {Object} [data] 额外数据
     */
    error(module, message, data = null) {
        this.log(module, 'error', message, data);
    }

    /**
     * 调试日志快捷方法
     * @param {string} module 模块名称
     * @param {string} message 日志消息
     * @param {Object} [data] 额外数据
     */
    debug(module, message, data = null) {
        this.log(module, 'debug', message, data);
    }

    /**
     * 信息日志快捷方法
     * @param {string} module 模块名称
     * @param {string} message 日志消息
     * @param {Object} [data] 额外数据
     */
    info(module, message, data = null) {
        this.log(module, 'info', message, data);
    }

    /**
     * 警告日志快捷方法
     * @param {string} module 模块名称
     * @param {string} message 日志消息
     * @param {Object} [data] 额外数据
     */
    warn(module, message, data = null) {
        this.log(module, 'warn', message, data);
    }
}

// 导出全局类定义和单例
self.Logger = Logger;
self.logger = Logger._instance || new Logger();
