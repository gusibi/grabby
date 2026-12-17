// 日志查看器脚本

let allLogs = [];
let activeFilters = {
    level: 'all',
    module: '',
    search: '',
    startTime: null,
    endTime: null
};
const expandedKeys = new Set();

const logsEl = document.getElementById('logs');
const summaryEl = document.getElementById('result-summary');
const clearBtn = document.getElementById('clear-logs');
const refreshBtn = document.getElementById('refresh-logs');
const moduleFilter = document.getElementById('module-filter');

let lastModuleOptionsKey = '';

// 根据当前日志动态列出出现过的模块
function populateModuleFilter() {
    const modules = Array.from(new Set(allLogs.map(log => log.module || 'app'))).sort();
    const selected = activeFilters.module;
    const key = modules.join('|') + '#' + selected;
    if (key === lastModuleOptionsKey) return;
    lastModuleOptionsKey = key;

    if (selected && !modules.includes(selected)) {
        activeFilters.module = '';
    }
    moduleFilter.textContent = '';
    const allOption = document.createElement('option');
    allOption.value = '';
    allOption.textContent = '全部模块';
    moduleFilter.appendChild(allOption);
    for (const name of modules) {
        const option = document.createElement('option');
        option.value = name;
        option.textContent = name;
        moduleFilter.appendChild(option);
    }
    moduleFilter.value = activeFilters.module;
}

// 从存储中加载日志
async function loadLogs() {
    const result = await chrome.storage.local.get(['captureLogs']);
    allLogs = Array.isArray(result.captureLogs) ? result.captureLogs : [];
    populateModuleFilter();
    applyFiltersAndRender();
}

function logSearchText(log) {
    const parts = [log.module, log.level, log.message, log.error];
    if (log.data != null) {
        try {
            parts.push(typeof log.data === 'string' ? log.data : JSON.stringify(log.data));
        } catch (_) {}
    }
    return parts.filter(Boolean).join(' ').toLowerCase();
}

// 应用过滤器并渲染日志
function applyFiltersAndRender() {
    let filteredLogs = allLogs;

    if (activeFilters.level !== 'all') {
        filteredLogs = filteredLogs.filter(log => log.level === activeFilters.level);
    }

    if (activeFilters.module) {
        filteredLogs = filteredLogs.filter(log => (log.module || 'app') === activeFilters.module);
    }

    if (activeFilters.search) {
        const searchLower = activeFilters.search.toLowerCase();
        filteredLogs = filteredLogs.filter(log => logSearchText(log).includes(searchLower));
    }

    if (activeFilters.startTime) {
        filteredLogs = filteredLogs.filter(log => new Date(log.timestamp) >= new Date(activeFilters.startTime));
    }
    if (activeFilters.endTime) {
        filteredLogs = filteredLogs.filter(log => new Date(log.timestamp) <= new Date(activeFilters.endTime));
    }

    const hasActiveFilter = activeFilters.level !== 'all' || activeFilters.module || activeFilters.search || activeFilters.startTime || activeFilters.endTime;
    if (hasActiveFilter) {
        summaryEl.textContent = `显示 ${filteredLogs.length} / 共 ${allLogs.length} 条`;
    } else {
        summaryEl.textContent = `共 ${allLogs.length} 条`;
    }
    if (clearBtn) clearBtn.disabled = allLogs.length === 0;

    renderLogs(filteredLogs);
}

function dayLabel(date) {
    const now = new Date();
    const startOfDay = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    const diffDays = Math.round((startOfDay(now) - startOfDay(date)) / 86400000);
    if (diffDays === 0) return '今天';
    if (diffDays === 1) return '昨天';
    return `${date.getFullYear()} 年 ${date.getMonth() + 1} 月 ${date.getDate()} 日`;
}

function dayKey(date) {
    return `${date.getFullYear()}-${date.getMonth() + 1}-${date.getDate()}`;
}

function formatTime(ts) {
    const date = new Date(ts);
    if (Number.isNaN(date.getTime())) return '';
    return date.toLocaleTimeString('zh-CN', { hour12: false });
}

function renderEmpty() {
    logsEl.textContent = '';
    const empty = document.createElement('div');
    empty.className = 'empty';

    const icon = document.createElement('div');
    icon.className = 'empty-icon';
    icon.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M8 6h13M8 12h13M8 18h13"/><circle cx="4" cy="6" r=".9"/><circle cx="4" cy="12" r=".9"/><circle cx="4" cy="18" r=".9"/></svg>';
    empty.appendChild(icon);

    const title = document.createElement('h2');
    title.textContent = allLogs.length === 0 ? '还没有日志' : '没有找到匹配的日志';
    empty.appendChild(title);

    const desc = document.createElement('p');
    desc.textContent = allLogs.length === 0
        ? '在弹窗里截图或提取网页后，这里会记录每次抓取的内容。'
        : '试试清除级别、时间或关键词筛选。';
    empty.appendChild(desc);

    logsEl.appendChild(empty);
}

function dataKey(log) {
    return `${log.timestamp}|${log.module}|${log.level}|${log.message}`;
}

function buildEntry(log) {
    const level = ['debug', 'info', 'warn', 'error'].includes(log.level) ? log.level : 'info';
    const entry = document.createElement('article');
    entry.className = `log-entry level-${level}`;

    const dot = document.createElement('span');
    dot.className = 'level-dot';
    dot.setAttribute('aria-hidden', 'true');
    entry.appendChild(dot);

    const main = document.createElement('div');
    main.className = 'entry-main';

    const head = document.createElement('div');
    head.className = 'entry-head';

    const levelLabel = document.createElement('span');
    levelLabel.className = 'level-label';
    levelLabel.textContent = level.toUpperCase();
    head.appendChild(levelLabel);

    const module = document.createElement('span');
    module.className = 'module';
    module.textContent = log.module || 'app';
    head.appendChild(module);

    const timestamp = document.createElement('time');
    timestamp.className = 'timestamp';
    timestamp.dateTime = log.timestamp || '';
    timestamp.textContent = formatTime(log.timestamp);
    head.appendChild(timestamp);
    main.appendChild(head);

    const message = document.createElement('p');
    message.className = 'message';
    message.textContent = log.message || '';
    main.appendChild(message);

    if (log.error) {
        const errorEl = document.createElement('p');
        errorEl.className = 'error-line';
        errorEl.textContent = `错误：${log.error}`;
        main.appendChild(errorEl);
    }

    if (log.data != null) {
        const key = dataKey(log);
        let dataText;
        try {
            dataText = typeof log.data === 'string' ? log.data : JSON.stringify(log.data, null, 2);
        } catch (_) {
            dataText = String(log.data);
        }
        const details = document.createElement('details');
        details.className = 'entry-data';
        if (expandedKeys.has(key)) details.open = true;
        details.addEventListener('toggle', () => {
            if (details.open) expandedKeys.add(key);
            else expandedKeys.delete(key);
        });

        const summary = document.createElement('summary');
        summary.textContent = '查看附加数据';
        details.appendChild(summary);

        const pre = document.createElement('pre');
        pre.textContent = dataText;
        details.appendChild(pre);
        main.appendChild(details);
    }

    entry.appendChild(main);
    return entry;
}

// 渲染日志到页面（全程使用 textContent，避免页面标题/正文注入 HTML）
function renderLogs(logs) {
    logsEl.textContent = '';

    if (logs.length === 0) {
        renderEmpty();
        return;
    }

    // 倒序显示，并按自然日分组
    const ordered = logs.slice().reverse();
    let currentDayKey = null;
    let currentDayCount = 0;
    let groupEl = null;

    const startHeading = (date, count) => {
        const heading = document.createElement('div');
        heading.className = 'day-heading';
        const label = document.createElement('span');
        label.textContent = dayLabel(date);
        const countEl = document.createElement('span');
        countEl.textContent = `${count} 条`;
        heading.appendChild(label);
        heading.appendChild(countEl);
        logsEl.appendChild(heading);
    };

    // 先计算每天条数，保证分组标题显示完整数量
    const dayCounts = new Map();
    for (const log of ordered) {
        const date = new Date(log.timestamp);
        const key = dayKey(date);
        dayCounts.set(key, (dayCounts.get(key) || 0) + 1);
    }

    for (const log of ordered) {
        const date = new Date(log.timestamp);
        const key = dayKey(date);
        if (key !== currentDayKey) {
            currentDayKey = key;
            currentDayCount = dayCounts.get(key) || 0;
            startHeading(date, currentDayCount);
            groupEl = null;
        }
        logsEl.appendChild(buildEntry(log));
    }
}

// 清除所有日志
async function clearLogs() {
    if (allLogs.length > 0 && !window.confirm('确定清除全部日志吗？此操作无法撤销。')) return;
    await chrome.storage.local.remove('captureLogs');
    allLogs = [];
    expandedKeys.clear();
    populateModuleFilter();
    applyFiltersAndRender();
}

function flashRefresh() {
    if (!refreshBtn) return;
    refreshBtn.classList.remove('is-spinning');
    void refreshBtn.offsetWidth;
    refreshBtn.classList.add('is-spinning');
}

// 初始化页面
async function init() {
    document.querySelectorAll('.segmented button').forEach(button => {
        button.addEventListener('click', () => {
            document.querySelectorAll('.segmented button').forEach(btn => {
                btn.classList.remove('active');
                btn.setAttribute('aria-pressed', 'false');
            });
            button.classList.add('active');
            button.setAttribute('aria-pressed', 'true');
            activeFilters.level = button.dataset.level || 'all';
            applyFiltersAndRender();
        });
    });

    moduleFilter.addEventListener('change', (e) => {
        activeFilters.module = e.target.value;
        applyFiltersAndRender();
    });

    const searchInput = document.getElementById('search');
    searchInput.addEventListener('input', (e) => {
        activeFilters.search = e.target.value.trim();
        applyFiltersAndRender();
    });

    const startTimeInput = document.getElementById('start-time');
    const endTimeInput = document.getElementById('end-time');

    startTimeInput.addEventListener('change', (e) => {
        activeFilters.startTime = e.target.value || null;
        applyFiltersAndRender();
    });

    endTimeInput.addEventListener('change', (e) => {
        activeFilters.endTime = e.target.value || null;
        applyFiltersAndRender();
    });

    refreshBtn.addEventListener('click', async () => {
        flashRefresh();
        await loadLogs();
    });
    clearBtn.addEventListener('click', clearLogs);

    // 后台有新日志写入时自动刷新
    chrome.storage.onChanged.addListener((changes, areaName) => {
        if (areaName === 'local' && changes.captureLogs) {
            loadLogs();
        }
    });

    await loadLogs();
}

document.addEventListener('DOMContentLoaded', init);
