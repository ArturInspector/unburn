import Clutter from 'gi://Clutter';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import GObject from 'gi://GObject';
import Soup from 'gi://Soup?version=3.0';
import St from 'gi://St';

import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';
import * as PopupMenu from 'resource:///org/gnome/shell/ui/popupMenu.js';

const API_BASE = 'http://127.0.0.1:4242';
const POLL_SECONDS = 20;

const UnburnIndicator = GObject.registerClass(
class UnburnIndicator extends PanelMenu.Button {
    _init(extPath) {
        super._init(0.0, 'UNBURN');

        this._extPath = extPath;
        this._session = new Soup.Session({timeout: 4});
        this._state = null;
        this._flameGIcon = Gio.icon_new_for_string(`${extPath}/unburn-flame.svg`);

        // Top Bar compact flame icon + optional live metric
        const panelBox = new St.BoxLayout({
            style_class: 'unburn-panel-box',
            y_align: Clutter.ActorAlign.CENTER,
        });
        this._panelIcon = new St.Icon({
            gicon: this._flameGIcon,
            style_class: 'unburn-panel-icon',
            y_align: Clutter.ActorAlign.CENTER,
        });
        this._panelLabel = new St.Label({
            text: '',
            style_class: 'unburn-panel-label',
            y_align: Clutter.ActorAlign.CENTER,
        });
        panelBox.add_child(this._panelIcon);
        panelBox.add_child(this._panelLabel);
        this.add_child(panelBox);

        // Popover menu container
        const containerItem = new PopupMenu.PopupBaseMenuItem({
            reactive: false,
            can_focus: false,
        });
        this._root = new St.BoxLayout({
            vertical: true,
            style_class: 'unburn-popover',
        });
        containerItem.add_child(this._root);
        this.menu.addMenuItem(containerItem);

        this.menu.connect('open-state-changed', (_menu, open) => {
            if (open)
                this._fetchOverview();
        });

        this._render();
        this._fetchOverview();
        this._timerId = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, POLL_SECONDS, () => {
            this._fetchOverview();
            return GLib.SOURCE_CONTINUE;
        });
    }

    _fetchOverview() {
        const msg = Soup.Message.new('GET', `${API_BASE}/api/overview`);
        this._session.send_and_read_async(msg, GLib.PRIORITY_DEFAULT, null, (sess, res) => {
            try {
                const bytes = sess.send_and_read_finish(res);
                if (msg.get_status() !== Soup.Status.OK) {
                    this._state = null;
                    this._render();
                    return;
                }
                const text = new TextDecoder('utf-8').decode(bytes.get_data());
                this._state = JSON.parse(text);
            } catch {
                this._state = null;
            }
            this._render();
        });
    }

    _triggerRescan() {
        const msg = Soup.Message.new('POST', `${API_BASE}/api/discover/rescan`);
        this._session.send_and_read_async(msg, GLib.PRIORITY_DEFAULT, null, (sess, res) => {
            try {
                sess.send_and_read_finish(res);
            } catch {}
            this._fetchOverview();
        });
    }

    _openUrl(url) {
        try {
            Gio.AppInfo.launch_default_for_uri(url, null);
        } catch {}
        this.menu.close();
    }

    _render() {
        this._root.destroy_all_children();

        const live = this._state !== null;
        const summary = this._state?.summary || {
            total_extracted_usd: 0,
            total_wasted_usd: 0,
            waste_pct: 0,
        };
        const subs = this._state?.subscriptions || [];
        const queue = this._state?.queue || [];

        this._panelLabel.set_text(live ? `${Math.round(summary.waste_pct || 0)}%` : '');

        // Header: flame + UNBURN
        const header = new St.BoxLayout({style_class: 'unburn-header', x_expand: true});
        header.add_child(new St.Icon({gicon: this._flameGIcon, style_class: 'unburn-panel-icon'}));
        header.add_child(new St.Label({text: 'UNBURN', style_class: 'unburn-brand', y_align: Clutter.ActorAlign.CENTER}));
        this._root.add_child(header);

        const metricRow = new St.BoxLayout({style_class: 'unburn-metric-row', x_expand: true});
        if (!live) {
            metricRow.add_child(new St.Label({text: 'DAEMON OFFLINE', style_class: 'unburn-muted'}));
        } else {
            const active5h = subs.find(s => s.window_5h_pct != null);
            const pctLabel = active5h ? `${active5h.window_5h_pct}% 5H` : `${Math.round(this._data?.summary?.waste_pct || 0)}% FREE`;
            const nameLabel = active5h ? active5h.name.replace(/\s*\(\$\d+\)/, '').toUpperCase() : 'QUOTA';
            metricRow.add_child(new St.Label({
                text: pctLabel,
                style_class: 'unburn-metric-val',
            }));
            metricRow.add_child(new St.Label({
                text: nameLabel,
                style_class: 'unburn-metric-pct',
            }));
        }
        this._root.add_child(metricRow);

        // Compact live bars for top 3 subscriptions
        if (live && subs.length > 0) {
            for (const sub of subs.slice(0, 3)) {
                const card = new St.BoxLayout({vertical: true, style_class: 'unburn-sub-row', reactive: true});
                const top = new St.BoxLayout({x_expand: true});
                const cleanName = String(sub.name || 'PLAN').replace(/\s*\(\$\d+\)/, '').toUpperCase();
                const pct = Math.max(0, Math.min(100, Math.round(sub.utilization_pct || 0)));
                top.add_child(new St.Label({text: cleanName, style_class: 'unburn-sub-name', x_expand: true}));
                top.add_child(new St.Label({text: `${pct}%`, style_class: 'unburn-sub-pct'}));
                card.add_child(top);

                const track = new St.Bin({style_class: 'unburn-track', x_expand: true, x_align: Clutter.ActorAlign.START});
                const w = pct > 0 ? Math.max(8, Math.round((pct / 100) * 212)) : 0;
                track.set_child(new St.Widget({style_class: 'unburn-fill', width: w}));
                card.add_child(track);

                card.connect('button-press-event', () => {
                    this._openUrl(sub.manage_url || API_BASE);
                    return Clutter.EVENT_STOP;
                });
                this._root.add_child(card);
            }
        }

        // Action rows matching brand popover
        const dashBtn = new St.Button({
            label: 'DASHBOARD ↗',
            style_class: 'unburn-nav-btn unburn-nav-btn-active',
            x_expand: true,
        });
        dashBtn.connect('clicked', () => this._openUrl(API_BASE));
        this._root.add_child(dashBtn);

        const subsBtn = new St.Button({
            label: `SUBSCRIPTIONS (${subs.length})`,
            style_class: 'unburn-nav-btn',
            x_expand: true,
        });
        subsBtn.connect('clicked', () => this._openUrl(API_BASE));
        this._root.add_child(subsBtn);

        const autoBtn = new St.Button({
            label: queue.length > 0 ? `AUTO-BURN (${queue.length} QUEUED)` : 'RESCAN ACCOUNTS',
            style_class: 'unburn-nav-btn',
            x_expand: true,
        });
        autoBtn.connect('clicked', () => this._triggerRescan());
        this._root.add_child(autoBtn);
    }

    destroy() {
        if (this._timerId) {
            GLib.source_remove(this._timerId);
            this._timerId = 0;
        }
        if (this._session) {
            this._session.abort();
            this._session = null;
        }
        super.destroy();
    }
});

export default class UnburnExtension extends Extension {
    enable() {
        this._indicator = new UnburnIndicator(this.path);
        Main.panel.addToStatusArea(this.uuid, this._indicator);
    }

    disable() {
        if (this._indicator) {
            this._indicator.destroy();
            this._indicator = null;
        }
    }
}
