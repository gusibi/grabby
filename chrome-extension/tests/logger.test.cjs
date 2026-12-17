const { test } = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');

const source = fs.readFileSync(path.join(__dirname, '../lib/logger.js'), 'utf8');

function harness(initial = {}) {
    const store = { ...initial };
    const context = vm.createContext({
        console: { log() {}, warn() {}, error() {} },
        chrome: {
            runtime: { lastError: null },
            storage: {
                local: {
                    get(keys, cb) {
                        const out = {};
                        for (const key of [].concat(keys)) out[key] = store[key];
                        cb(out);
                    },
                    set(data, cb) {
                        Object.assign(store, data);
                        if (cb) cb();
                    },
                    remove(key, cb) {
                        delete store[key];
                        if (cb) cb();
                    },
                },
            },
        },
        self: {},
    });
    vm.runInContext(source, context);
    return { context, store, logger: context.self.logger };
}

test('logger restores stored logs before appending new entries', async () => {
    const old = { timestamp: '2026-01-01T00:00:00.000Z', module: 'grab', level: 'info', message: 'old entry', data: null };
    const { logger, store } = harness({ captureLogs: [old] });
    logger.info('grab', 'new entry', { url: 'https://example.com' });
    await logger.writeQueue;
    assert.equal(store.captureLogs.length, 2);
    assert.equal(store.captureLogs[0].message, 'old entry');
    assert.equal(store.captureLogs[1].message, 'new entry');
});

test('logger is a singleton across loads and constructs', async () => {
    const { context, logger } = harness();
    assert.equal(new context.self.Logger(), logger);
    assert.equal(context.self.logger, logger);
});

test('logger compacts oversized data so storage quota is not exceeded', async () => {
    const { logger, store } = harness();
    logger.info('grab', 'huge', { body: 'x'.repeat(500000), items: new Array(100).fill({ body: 'y'.repeat(1000) }) });
    await logger.writeQueue;
    const serialized = JSON.stringify(store.captureLogs);
    assert.ok(serialized.length < 5000, `stored log should stay small, got ${serialized.length}`);
    assert.ok(store.captureLogs[0].data.body.length <= 301);
});

test('clearLogs persists an empty list', async () => {
    const old = { timestamp: '2026-01-01T00:00:00.000Z', module: 'grab', level: 'info', message: 'old', data: null };
    const { logger, store } = harness({ captureLogs: [old] });
    await logger.clearLogs();
    assert.equal(JSON.stringify(store.captureLogs), '[]');
});
