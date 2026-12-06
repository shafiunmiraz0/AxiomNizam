/* ===================================================
   ANONT Recon Console — Frontend logic
   =================================================== */
(function () {
    'use strict';

    const API = (typeof window.resolveBackendURL === 'function')
        ? window.resolveBackendURL()
        : (window.BACKEND_URL || 'http://localhost:8000');
    const BASE = API + '/api/v1/anont';

    const state = {
        status: null,
        presets: [],
        scans: [],
        selected: null,
        events: [],
        eventType: '',
        busy: false,
        bannerTimer: null
    };

    // ── HTTP helpers ────────────────────────────────────────────────

    function authHeaders(withJSON) {
        if (typeof getAuthHeaders === 'function') {
            const headers = getAuthHeaders();
            if (!withJSON) delete headers['Content-Type'];
            return headers;
        }
        const headers = {};
        const token = localStorage.getItem('authToken') || readCookie('authToken');
        if (token) headers.Authorization = token.startsWith('Bearer ') ? token : 'Bearer ' + token;
        if (withJSON) headers['Content-Type'] = 'application/json';
        return headers;
    }

    function readCookie(name) {
        const prefix = name + '=';
        const parts = document.cookie.split(';');
        for (let i = 0; i < parts.length; i++) {
            const item = parts[i].trim();
            if (item.indexOf(prefix) === 0) return decodeURIComponent(item.substring(prefix.length));
        }
        return '';
    }

    async function request(path, options) {
        const opts = options || {};
        const res = await fetch(BASE + path, {
            method: opts.method || 'GET',
            headers: authHeaders(!!opts.body),
            body: opts.body ? JSON.stringify(opts.body) : undefined
        });

        let data = null;
        const text = await res.text();
        if (text) {
            try {
                data = JSON.parse(text);
            } catch (_) {
                data = { raw: text };
            }
        }

        if (!res.ok) {
            const message = (data && (data.error || data.message)) || (res.status + ' ' + res.statusText);
            const err = new Error(message);
            err.status = res.status;
            err.data = data;
            throw err;
        }
        return data;
    }

    // ── Formatting helpers ─────────────────────────────────────────

    function $(id) { return document.getElementById(id); }

    function setText(id, value) {
        const node = $(id);
        if (node) node.textContent = value;
    }

    function esc(value) {
        return String(value === null || value === undefined ? '' : value)
            .replace(/&/g, '&amp;')
            .replace(/</g, '&lt;')
            .replace(/>/g, '&gt;')
            .replace(/"/g, '&quot;')
            .replace(/'/g, '&#39;');
    }

    function fmtNum(n) {
        const value = Number(n || 0);
        if (value >= 1e9) return (value / 1e9).toFixed(1) + 'B';
        if (value >= 1e6) return (value / 1e6).toFixed(1) + 'M';
        if (value >= 1e3) return (value / 1e3).toFixed(1) + 'K';
        return String(value);
    }

    function fmtTime(raw) {
        if (!raw) return '—';
        const d = new Date(raw);
        if (isNaN(d.getTime())) return '—';
        return d.toLocaleString();
    }

    function fmtEventTime(raw) {
        if (!raw) return '—';
        const d = new Date(Number(raw) * 1000);
        if (isNaN(d.getTime())) return '—';
        return d.toLocaleTimeString();
    }

    function fmtDurationNs(ns) {
        const value = Number(ns || 0);
        if (!value || value <= 0) return '—';
        const seconds = Math.round(value / 1e9);
        return fmtSeconds(seconds);
    }

    function fmtSeconds(seconds) {
        const s = Math.max(0, Math.round(Number(seconds || 0)));
        if (s < 60) return s + 's';
        const m = Math.floor(s / 60);
        const rs = s % 60;
        if (m < 60) return m + 'm ' + rs + 's';
        const h = Math.floor(m / 60);
        const rm = m % 60;
        return h + 'h ' + rm + 'm';
    }

    function scanDuration(scan) {
        if (!scan) return '—';
        if (!scan.started_at) return '—';
        const start = new Date(scan.started_at).getTime();
        const end = scan.finished_at ? new Date(scan.finished_at).getTime() : Date.now();
        if (isNaN(start) || isNaN(end)) return '—';
        return fmtSeconds((end - start) / 1000);
    }

    function truncate(value, n) {
        const s = String(value === null || value === undefined ? '' : value);
        return s.length > n ? s.substring(0, n) + '…' : s;
    }

    function splitList(raw) {
        return String(raw || '')
            .split(/[\n,]+/)
            .map(function (item) { return item.trim(); })
            .filter(Boolean);
    }

    function unique(items) {
        const seen = {};
        return items.filter(function (item) {
            const key = item.toLowerCase();
            if (seen[key]) return false;
            seen[key] = true;
            return true;
        });
    }

    function statusClass(status) {
        switch (String(status || '').toLowerCase()) {
            case 'running': return 'anont-pill-running';
            case 'queued': return 'anont-pill-queued';
            case 'completed': return 'anont-pill-ok';
            case 'failed': return 'anont-pill-danger';
            case 'cancelled': return 'anont-pill-warn';
            default: return 'anont-pill-muted';
        }
    }

    function isActive(scan) {
        const s = String((scan && scan.status) || '').toLowerCase();
        return s === 'running' || s === 'queued';
    }

    // ── Banner ─────────────────────────────────────────────────────

    function showBanner(message, kind) {
        const banner = $('anontBanner');
        if (!banner) return;
        banner.className = 'anont-banner anont-banner-' + (kind || 'info');
        banner.textContent = message;
        banner.style.display = 'block';
        if (state.bannerTimer) clearTimeout(state.bannerTimer);
        state.bannerTimer = setTimeout(function () {
            banner.style.display = 'none';
        }, kind === 'error' ? 10000 : 6000);
    }

    // ── Tabs ───────────────────────────────────────────────────────

    function switchTab(tab) {
        const tabs = document.querySelectorAll('.anont-tab');
        const panels = document.querySelectorAll('.anont-panel');
        tabs.forEach(function (btn) {
            const active = btn.getAttribute('data-tab') === tab;
            btn.classList.toggle('active', active);
            btn.setAttribute('aria-selected', active ? 'true' : 'false');
        });
        panels.forEach(function (panel) {
            panel.classList.toggle('active', panel.id === 'anont-panel-' + tab);
        });

        const hashMap = { overview: '#overview', new: '#new-scan', scans: '#scans', detail: '#detail' };
        if (hashMap[tab] && window.location.hash !== hashMap[tab]) {
            history.replaceState(null, '', hashMap[tab]);
        }

        if (tab === 'overview') { loadStats(); loadScans(); }
        if (tab === 'new') { ensurePresets(); }
        if (tab === 'scans') { loadScans(); }
        if (tab === 'detail' && state.selected) { loadDetail(); loadDetailEvents(); }
    }

    // ── Status / config ────────────────────────────────────────────

    async function loadStatus() {
        try {
            const data = await request('/status');
            state.status = data;
            renderStatus(data);
        } catch (err) {
            setText('anontAvailability', 'Unavailable');
            const badge = $('anontAvailability');
            if (badge) badge.className = 'anont-pill anont-pill-danger';
            renderStatusError(err.message);
        }
    }

    function renderStatus(data) {
        const badge = $('anontAvailability');
        if (badge) {
            const ok = data.enabled && data.available;
            badge.className = 'anont-pill ' + (ok ? 'anont-pill-ok' : (data.enabled ? 'anont-pill-danger' : 'anont-pill-muted'));
            badge.textContent = !data.enabled
                ? 'Module disabled'
                : (data.available ? 'Engine ready' : 'anont binary missing');
        }

        const version = data.probe && data.probe.version ? data.probe.version : '—';
        const binaryPath = data.probe && data.probe.path ? data.probe.path : data.binary;
        const rows = [
            ['Enabled', data.enabled ? 'yes' : 'no'],
            ['Available', data.available ? 'yes' : 'no'],
            ['Binary', binaryPath || '—'],
            ['Version', version],
            ['Default preset', data.default_preset || '—'],
            ['Default timeout', data.timeout || '—'],
            ['Max timeout', data.max_timeout || '—'],
            ['Max concurrency', String(data.max_concurrent || 0)],
            ['Max targets', String(data.max_targets || 0)],
            ['Retained events / scan', String(data.max_events_per_scan || 0)],
            ['Output directory', data.output_dir || '—']
        ];
        const list = $('anontModuleStatus');
        if (list) {
            list.innerHTML = rows.map(function (row) {
                return '<div class="anont-status-row"><span>' + esc(row[0]) + '</span><strong class="anont-mono">' + esc(row[1]) + '</strong></div>';
            }).join('');
        }
        setText('anontStatusUpdated', 'updated ' + new Date().toLocaleTimeString());

        if (data.probe && data.probe.error && !data.available) {
            showBanner('ANONT engine unavailable: ' + data.probe.error, 'error');
        }

        const limits = $('anontFormLimits');
        if (limits) limits.textContent = (data.max_targets || '—') + ' targets max · ' + (data.max_concurrent || '—') + ' concurrent';

        const timeoutHint = $('anontTimeoutHint');
        if (timeoutHint) {
            timeoutHint.textContent = 'Default ' + (data.timeout || '—') + ' · max ' + (data.max_timeout || '—') + '.';
        }
        const timeoutInput = $('anontTimeout');
        if (timeoutInput && !timeoutInput.value && data.default_preset) {
            timeoutInput.placeholder = data.timeout || '30m';
        }
    }

    function renderStatusError(message) {
        const list = $('anontModuleStatus');
        if (list) {
            list.innerHTML = '<div class="anont-empty anont-empty-sm">' + esc(message || 'Unable to load module status.') + '</div>';
        }
    }

    async function loadPresets() {
        try {
            const data = await request('/presets');
            state.presets = Array.isArray(data.presets) ? data.presets : [];
            renderPresets();
        } catch (err) {
            showBanner('Failed to load presets: ' + err.message, 'error');
        }
    }

    function ensurePresets() {
        if (!state.presets.length) loadPresets();
    }

    function renderPresets() {
        const select = $('anontPreset');
        const extra = $('anontExtraPresets');
        const info = $('anontPresetInfo');
        const defaultPreset = state.status ? state.status.default_preset : '';

        if (select) {
            const current = select.value;
            select.innerHTML = '<option value="">Module default' + (defaultPreset ? ' (' + esc(defaultPreset) + ')' : '') + '</option>' +
                state.presets.map(function (preset) {
                    return '<option value="' + esc(preset.name) + '">' + esc(preset.name) + '</option>';
                }).join('');
            if (current) select.value = current;
            else if (defaultPreset) select.value = defaultPreset;
        }

        if (extra) {
            const selected = Array.from(extra.selectedOptions || []).map(function (opt) { return opt.value; });
            extra.innerHTML = state.presets.map(function (preset) {
                return '<option value="' + esc(preset.name) + '">' + esc(preset.name) + '</option>';
            }).join('');
            Array.from(extra.options).forEach(function (opt) {
                opt.selected = selected.indexOf(opt.value) !== -1;
            });
        }

        if (info) {
            if (!state.presets.length) {
                info.innerHTML = '<span class="anont-muted">No presets allowlisted.</span>';
            } else {
                info.innerHTML = state.presets.map(function (preset) {
                    return '<span class="anont-chip" title="' + esc(preset.description || '') + '">' +
                        esc(preset.name) +
                        (preset.description ? '<small>' + esc(preset.description) + '</small>' : '') +
                        '</span>';
                }).join('');
            }
        }
        updatePresetHint();
    }

    function updatePresetHint() {
        const select = $('anontPreset');
        const hint = $('anontPresetHint');
        if (!select || !hint) return;
        const found = state.presets.find(function (p) { return p.name === select.value; });
        hint.textContent = found && found.description ? found.description : 'Uses the module default preset.';
    }

    async function loadModules() {
        try {
            const data = await request('/modules');
            const modules = Array.isArray(data.modules) ? data.modules : [];
            const flags = Array.isArray(data.flags) ? data.flags : [];
            const modulesEl = $('anontAllowedModules');
            const flagsEl = $('anontAllowedFlags');

            if (modulesEl) {
                modulesEl.innerHTML = modules.length
                    ? modules.map(function (m) { return '<span class="anont-chip">' + esc(m) + '</span>'; }).join('')
                    : '<span class="anont-muted">' + esc(data.note || 'No individual modules allowlisted — use presets.') + '</span>';
            }
            if (flagsEl) {
                flagsEl.innerHTML = flags.length
                    ? flags.map(function (f) { return '<span class="anont-chip">' + esc(f) + '</span>'; }).join('')
                    : '<span class="anont-muted">No flags allowlisted.</span>';
            }
        } catch (err) {
            showBanner('Failed to load module allowlist: ' + err.message, 'error');
        }
    }

    async function loadStats() {
        try {
            const data = await request('/stats');
            setText('anontKpiTotal', fmtNum(data.total_scans));
            setText('anontKpiRunning', fmtNum(data.running));
            setText('anontKpiCompleted', fmtNum(data.completed));
            setText('anontKpiFailed', fmtNum(data.failed));
            setText('anontKpiCancelled', fmtNum(data.cancelled));
            setText('anontKpiEvents', fmtNum(data.total_events));
            setText('anontEventTotal', fmtNum(data.total_events) + ' events');
            renderBars('anontEventTypes', data.events_by_type || {}, 'No events captured yet.');
        } catch (err) {
            showBanner('Failed to load statistics: ' + err.message, 'error');
        }
    }

    function renderBars(containerId, counts, emptyText) {
        const container = $(containerId);
        if (!container) return;
        const entries = Object.keys(counts || {})
            .map(function (key) { return [key, Number(counts[key] || 0)]; })
            .filter(function (pair) { return pair[1] > 0; })
            .sort(function (a, b) { return b[1] - a[1]; })
            .slice(0, 10);

        if (!entries.length) {
            container.innerHTML = '<div class="anont-empty anont-empty-sm">' + esc(emptyText || 'No data yet.') + '</div>';
            return;
        }
        const max = Math.max.apply(null, entries.map(function (pair) { return pair[1]; })) || 1;
        container.innerHTML = entries.map(function (pair) {
            const pct = Math.max(4, Math.round((pair[1] / max) * 100));
            return '<div class="anont-bar-row">' +
                '<div class="anont-bar-label" title="' + esc(pair[0]) + '">' + esc(pair[0]) + '</div>' +
                '<div class="anont-bar-track"><div class="anont-bar-fill" style="width:' + pct + '%"></div></div>' +
                '<div class="anont-bar-value">' + fmtNum(pair[1]) + '</div>' +
                '</div>';
        }).join('');
    }

    // ── Scan list ──────────────────────────────────────────────────

    async function loadScans(options) {
        const opts = options || {};
        const status = ($('anontStatusFilter') || {}).value || '';
        const limit = ($('anontLimitFilter') || {}).value || '100';
        let path = '/scans?limit=' + encodeURIComponent(limit);
        if (status) path += '&status=' + encodeURIComponent(status);

        try {
            const data = await request(path);
            state.scans = Array.isArray(data.scans) ? data.scans : [];
            renderScanTable('anontScanRows', state.scans, false);
            renderScanTable('anontRecentRows', state.scans.slice(0, 5), true);
            setText('anontScanCount', String(data.total || state.scans.length));
            setText('anontScanSummary', state.scans.length + ' scan' + (state.scans.length === 1 ? '' : 's') + ' shown');

            if (state.selected) {
                const fresh = state.scans.find(function (scan) { return scan.id === state.selected.id; });
                if (fresh) state.selected = fresh;
            }
        } catch (err) {
            if (!opts.silent) showBanner('Failed to load scans: ' + err.message, 'error');
        }
    }

    function renderScanTable(tbodyId, scans, compact) {
        const body = $(tbodyId);
        if (!body) return;
        if (!scans.length) {
            body.innerHTML = '<tr><td colspan="' + (compact ? 7 : 8) + '"><div class="anont-empty anont-empty-sm">No scans found.</div></td></tr>';
            return;
        }
        body.innerHTML = scans.map(function (scan) {
            const id = esc(scan.id || '');
            const name = esc(scan.name || scan.id || '—');
            const targets = (scan.targets || []).join(', ');
            const presets = (scan.presets || []).join(', ');
            const actions = compact
                ? '<button class="anont-btn anont-btn-ghost anont-btn-sm" type="button" onclick="ANONT.openScan(\'' + id + '\')">View</button>'
                : '<div class="anont-row-actions">' +
                    '<button class="anont-btn anont-btn-ghost anont-btn-sm" type="button" onclick="ANONT.openScan(\'' + id + '\')">View</button>' +
                    (isActive(scan)
                        ? '<button class="anont-btn anont-btn-danger anont-btn-sm" type="button" onclick="ANONT.cancelScan(\'' + id + '\')">Cancel</button>'
                        : '<button class="anont-btn anont-btn-danger anont-btn-sm" type="button" onclick="ANONT.deleteScan(\'' + id + '\')">Delete</button>') +
                    '</div>';

            return '<tr>' +
                '<td><div class="anont-scan-name">' + name + '</div><div class="anont-mono anont-muted anont-tiny">' + id.slice(0, 8) + '…</div></td>' +
                '<td><span class="anont-pill ' + statusClass(scan.status) + '">' + esc(scan.status || 'unknown') + '</span></td>' +
                '<td title="' + esc(targets) + '">' + esc(truncate(targets, 38)) + '</td>' +
                '<td>' + esc(truncate(presets, 26)) + '</td>' +
                '<td>' + fmtNum(scan.event_count) + '</td>' +
                (compact ? '' : '<td>' + esc(scanDuration(scan)) + '</td>') +
                '<td>' + esc(fmtTime(scan.created_at)) + '</td>' +
                '<td>' + actions + '</td>' +
                '</tr>';
        }).join('');
    }

    // ── Detail ─────────────────────────────────────────────────────

    async function openScan(id) {
        if (!id) return;
        const known = state.scans.find(function (scan) { return scan.id === id; });
        if (known) state.selected = known;
        switchTab('detail');
        if (!known) {
            try {
                const data = await request('/scans/' + encodeURIComponent(id));
                state.selected = data.scan;
            } catch (err) {
                showBanner('Failed to load scan: ' + err.message, 'error');
                return;
            }
        }
        renderDetail();
        loadDetailEvents();
    }

    async function loadDetail(force) {
        if (!state.selected) return;
        try {
            const data = await request('/scans/' + encodeURIComponent(state.selected.id));
            state.selected = data.scan;
            const idx = state.scans.findIndex(function (scan) { return scan.id === state.selected.id; });
            if (idx !== -1) state.scans[idx] = state.selected;
            renderDetail();
            if (force) loadDetailEvents();
        } catch (err) {
            showBanner('Failed to refresh scan: ' + err.message, 'error');
        }
    }

    function renderDetail() {
        const scan = state.selected;
        const empty = $('anontDetailEmpty');
        const content = $('anontDetailContent');
        if (!scan) {
            if (empty) empty.style.display = '';
            if (content) content.style.display = 'none';
            return;
        }
        if (empty) empty.style.display = 'none';
        if (content) content.style.display = '';

        setText('anontDetailName', scan.name || scan.id || '—');
        setText('anontDetailId', scan.id || '—');
        const statusPill = $('anontDetailStatus');
        if (statusPill) {
            statusPill.className = 'anont-pill ' + statusClass(scan.status);
            statusPill.textContent = scan.status || 'unknown';
        }

        const cancelBtn = $('anontDetailCancel');
        const deleteBtn = $('anontDetailDelete');
        if (cancelBtn) cancelBtn.style.display = isActive(scan) ? '' : 'none';
        if (deleteBtn) deleteBtn.style.display = isActive(scan) ? 'none' : '';

        const meta = [
            ['Status', scan.status || '—'],
            ['Targets', (scan.targets || []).join(', ') || '—'],
            ['Presets', (scan.presets || []).join(', ') || '—'],
            ['Modules', (scan.modules || []).join(', ') || '—'],
            ['Flags', (scan.flags || []).join(', ') || '—'],
            ['Fast mode', scan.fast_mode ? 'yes' : 'no'],
            ['Timeout', fmtDurationNs(scan.timeout)],
            ['Created', fmtTime(scan.created_at)],
            ['Started', fmtTime(scan.started_at)],
            ['Finished', fmtTime(scan.finished_at)],
            ['Duration', scanDuration(scan)],
            ['Exit code', scan.exit_code === undefined ? '—' : String(scan.exit_code)],
            ['PID', scan.pid ? String(scan.pid) : '—'],
            ['Events', fmtNum(scan.event_count)],
            ['Output dir', scan.output_dir || '—'],
            ['Events file', scan.events_file || '—']
        ];
        const metaEl = $('anontDetailMeta');
        if (metaEl) {
            metaEl.innerHTML = meta.map(function (row) {
                return '<div><dt>' + esc(row[0]) + '</dt><dd class="' + (row[0] === 'Targets' || row[0] === 'Output dir' || row[0] === 'Events file' ? 'anont-mono' : '') + '">' + esc(row[1]) + '</dd></div>';
            }).join('');
        }

        setText('anontDetailEventTotal', fmtNum(scan.event_count) + ' events');
        renderBars('anontDetailEventCounts', scan.event_counts || {}, 'No events captured yet.');

        const errorCard = $('anontDetailErrorCard');
        const errorEl = $('anontDetailError');
        if (scan.error) {
            if (errorCard) errorCard.style.display = '';
            if (errorEl) errorEl.textContent = scan.error;
        } else if (errorCard) {
            errorCard.style.display = 'none';
        }

        const logEl = $('anontDetailLog');
        if (logEl) {
            logEl.textContent = (scan.log_tail && scan.log_tail.length)
                ? scan.log_tail.join('\n')
                : 'No log output retained.';
        }

        populateEventTypeFilter(scan);
    }

    function populateEventTypeFilter(scan) {
        const select = $('anontEventTypeFilter');
        if (!select) return;
        const counts = scan.event_counts || {};
        const types = Object.keys(counts).sort();
        const current = state.eventType;
        select.innerHTML = '<option value="">All event types</option>' + types.map(function (type) {
            return '<option value="' + esc(type) + '">' + esc(type) + ' (' + fmtNum(counts[type]) + ')</option>';
        }).join('');
        select.value = current && types.indexOf(current) !== -1 ? current : '';
    }

    async function loadDetailEvents() {
        if (!state.selected) return;
        const type = ($('anontEventTypeFilter') || {}).value || '';
        const limit = ($('anontEventLimit') || {}).value || '200';
        state.eventType = type;

        let path = '/scans/' + encodeURIComponent(state.selected.id) + '/events?limit=' + encodeURIComponent(limit);
        if (type) path += '&type=' + encodeURIComponent(type);

        try {
            const data = await request(path);
            state.events = Array.isArray(data.events) ? data.events : [];
            renderEvents(data);
        } catch (err) {
            showBanner('Failed to load events: ' + err.message, 'error');
        }
    }

    function renderEvents(data) {
        const body = $('anontEventRows');
        if (!body) return;
        if (!state.events.length) {
            body.innerHTML = '<tr><td colspan="6"><div class="anont-empty anont-empty-sm">No events retained for this filter.</div></td></tr>';
        } else {
            body.innerHTML = state.events.map(function (event) {
                const dataText = event.data
                    ? event.data
                    : (event.data_json ? JSON.stringify(event.data_json) : '');
                return '<tr>' +
                    '<td><span class="anont-event-type">' + esc(event.type || '—') + '</span></td>' +
                    '<td class="anont-event-data" title="' + esc(dataText) + '">' + esc(truncate(dataText, 90)) + '</td>' +
                    '<td class="anont-mono">' + esc(event.host || '—') + '</td>' +
                    '<td>' + esc(event.port || '—') + '</td>' +
                    '<td>' + esc(event.module || '—') + '</td>' +
                    '<td>' + esc(event.scope_distance === undefined ? '—' : event.scope_distance) + '</td>' +
                    '</tr>';
            }).join('');
        }
        const footer = $('anontEventFooter');
        if (footer) {
            footer.textContent = 'Showing ' + state.events.length + ' event' + (state.events.length === 1 ? '' : 's') +
                ' of ' + fmtNum((data && data.event_count) || 0) + ' retained';
        }
    }

    // ── Actions ────────────────────────────────────────────────────

    async function submitScan(event) {
        if (event) event.preventDefault();
        if (state.busy) return;

        const targets = unique(splitList(($('anontTargets') || {}).value));
        if (!targets.length) {
            showBanner('Add at least one target before starting a scan.', 'error');
            return;
        }

        const payload = {
            targets: targets,
            name: (($('anontName') || {}).value || '').trim(),
            description: (($('anontDescription') || {}).value || '').trim(),
            fast_mode: !!($('anontFastMode') || {}).checked
        };

        const preset = (($('anontPreset') || {}).value || '').trim();
        if (preset) payload.preset = preset;

        const extraSelect = $('anontExtraPresets');
        if (extraSelect) {
            const extra = Array.from(extraSelect.selectedOptions || []).map(function (opt) { return opt.value; });
            if (extra.length) payload.presets = extra;
        }

        const modules = splitList(($('anontModules') || {}).value);
        if (modules.length) payload.modules = modules;

        const flags = splitList(($('anontFlags') || {}).value);
        if (flags.length) payload.flags = flags;

        const timeout = (($('anontTimeout') || {}).value || '').trim();
        if (timeout) payload.timeout = timeout;

        const btn = $('anontSubmitBtn');
        state.busy = true;
        if (btn) { btn.disabled = true; btn.dataset.label = btn.innerHTML; btn.textContent = 'Starting…'; }

        try {
            const data = await request('/scans', { method: 'POST', body: payload });
            const scan = data && data.scan;
            showBanner('Scan accepted' + (scan && scan.id ? ': ' + scan.id.slice(0, 8) + '…' : ''), 'success');
            resetForm();
            await loadScans({ silent: true });
            if (scan && scan.id) {
                state.selected = scan;
                renderDetail();
                switchTab('detail');
                loadDetailEvents();
            }
        } catch (err) {
            showBanner('Scan rejected: ' + err.message, 'error');
        } finally {
            state.busy = false;
            if (btn) { btn.disabled = false; btn.innerHTML = btn.dataset.label || 'Start Scan'; }
        }
    }

    function resetForm() {
        const form = $('anontScanForm');
        if (form) form.reset();
        const preset = $('anontPreset');
        if (preset && state.status && state.status.default_preset) preset.value = state.status.default_preset;
        updatePresetHint();
    }

    async function cancelScan(id) {
        if (!id) return;
        if (!confirm('Cancel scan ' + id.slice(0, 8) + '…?')) return;
        try {
            await request('/scans/' + encodeURIComponent(id) + '/cancel', { method: 'POST' });
            showBanner('Cancellation requested.', 'warn');
            await loadScans({ silent: true });
            if (state.selected && state.selected.id === id) loadDetail();
        } catch (err) {
            showBanner('Cancel failed: ' + err.message, 'error');
        }
    }

    async function deleteScan(id) {
        if (!id) return;
        if (!confirm('Delete scan ' + id.slice(0, 8) + '…? This cannot be undone.')) return;
        try {
            await request('/scans/' + encodeURIComponent(id), { method: 'DELETE' });
            showBanner('Scan deleted.', 'success');
            if (state.selected && state.selected.id === id) {
                state.selected = null;
                state.events = [];
                renderDetail();
                switchTab('scans');
            }
            await loadScans({ silent: true });
        } catch (err) {
            showBanner('Delete failed: ' + err.message, 'error');
        }
    }

    function cancelSelected() {
        if (state.selected) cancelScan(state.selected.id);
    }

    function deleteSelected() {
        if (state.selected) deleteScan(state.selected.id);
    }

    // ── Boot & polling ─────────────────────────────────────────────

    async function refreshAll() {
        await Promise.all([loadStatus(), loadPresets(), loadModules(), loadStats(), loadScans()]);
        if (state.selected) {
            await loadDetail();
            loadDetailEvents();
        }
    }

    function startPolling() {
        setInterval(function () {
            if (document.hidden) return;
            const active = state.scans.some(isActive);
            if (active) loadScans({ silent: true });
            if (state.selected && isActive(state.selected)) {
                loadDetail();
                loadDetailEvents();
            }
        }, 8000);

        setInterval(function () {
            if (document.hidden) return;
            loadStatus();
            loadStats();
        }, 30000);
    }

    function handleHash() {
        const hash = (window.location.hash || '').replace('#', '').toLowerCase();
        if (hash === 'new-scan' || hash === 'new') return switchTab('new');
        if (hash === 'scans') return switchTab('scans');
        if (hash === 'detail') return switchTab('detail');
        if (hash === 'overview' || hash === '') return switchTab('overview');
        return undefined;
    }

    document.addEventListener('DOMContentLoaded', function () {
        if (!$('anont-panel-overview')) return;
        const preset = $('anontPreset');
        if (preset) preset.addEventListener('change', updatePresetHint);

        refreshAll().then(handleHash);
        startPolling();
        window.addEventListener('hashchange', handleHash);
    });

    window.ANONT = {
        switchTab: switchTab,
        refreshAll: refreshAll,
        loadStatus: loadStatus,
        loadScans: loadScans,
        loadStats: loadStats,
        loadDetail: loadDetail,
        loadDetailEvents: loadDetailEvents,
        openScan: openScan,
        submitScan: submitScan,
        resetForm: resetForm,
        cancelScan: cancelScan,
        deleteScan: deleteScan,
        cancelSelected: cancelSelected,
        deleteSelected: deleteSelected
    };
})();
