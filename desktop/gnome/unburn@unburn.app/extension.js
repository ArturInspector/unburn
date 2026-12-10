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
    _init() {
        super._init(0.0, 'Unburn');

        this._session = new Soup.Session({timeout: 4});
        this._state = null;

        // Top bar compact pill
        const panelBox = new St.BoxLayout({
            style_class: 'unburn-panel-box',
            y_align: Clutter.ActorAlign.CENTER,
        });
        this._panelDot = new St.Widget({
            style_class: 'unburn-panel-dot',
            y_align: Clutter.ActorAlign.CENTER,
        });
        this._panelLabel = new St.Label({
            text: 'Unburn',
            style_class: 'unburn-panel-label',
            y_align: Clutter.ActorAlign.CENTER,
        });
        panelBox.add_child(this._panelDot);
        panelBox.add_child(this._panelLabel);
        this.add_child(panelBox);

        // Popover container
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

        // Update Top Bar pill
        this._panelDot.remove_style_class_name('unburn-panel-dot-on');
        this._panelDot.remove_style_class_name('unburn-panel-dot-warn');
        if (!live) {
            this._panelLabel.set_text('Unburn');
        } else {
            const pct = Math.round(summary.waste_pct || 0);
            this._panelDot.add_style_class_name(pct >= 50 ? 'unburn-panel-dot-warn' : 'unburn-panel-dot-on');
            this._panelLabel.set_text(`$${Number(summary.total_extracted_usd || 0).toFixed(0)} · ${pct}%`);
        }

        // Header row
        const header = new St.BoxLayout({style_class: 'unburn-header', x_expand: true});
        header.add_child(new St.Label({text: 'Unburn', style_class: 'unburn-brand', x_expand: true}));
        const statusDot = new St.Widget({
            style_class: live ? 'unburn-panel-dot unburn-panel-dot-on' : 'unburn-panel-dot',
            y_align: Clutter.ActorAlign.CENTER,
        });
        header.add_child(statusDot);
        this._root.add_child(header);

        // Hero card
        const hero = new St.BoxLayout({vertical: true, style_class: 'unburn-hero'});
        if (!live) {
            hero.add_child(new St.Label({text: 'Daemon offline', style_class: 'unburn-sub-name'}));
            hero.add_child(new St.Label({text: 'Run: unburn start --no-open', style_class: 'unburn-muted'}));
        } else {
            hero.add_child(new St.Label({
                text: `$${Number(summary.total_extracted_usd || 0).toFixed(2)}`,
                style_class: 'unburn-hero-val',
            }));
            const subRow = new St.BoxLayout({style: 'spacing: 6px;'});
            subRow.add_child(new St.Label({
                text: `Burn (30d) $${Number(summary.total_wasted_usd || 0).toFixed(2)} ·`,
                style_class: 'unburn-hero-sub',
            }));
            subRow.add_child(new St.Label({
                text: `${Math.round(summary.waste_pct || 0)}%`,
                style_class: 'unburn-hero-bad',
            }));
            hero.add_child(subRow);
        }
        this._root.add_child(hero);

        // Subscriptions list (top 5)
        if (live && subs.length === 0) {
            this._root.add_child(new St.Label({
                text: 'No AI tools detected yet. Click Rescan or visit an AI site.',
                style_class: 'unburn-muted',
            }));
        } else if (live) {
            for (const sub of subs.slice(0, 5)) {
                const card = new St.BoxLayout({vertical: true, style_class: 'unburn-sub-card', reactive: true});
                const top = new St.BoxLayout({style_class: 'unburn-sub-top', x_expand: true});

                const cleanName = String(sub.name || 'Plan').replace(/\s*\(\$\d+\)/, '');
                top.add_child(new St.Label({text: cleanName, style_class: 'unburn-sub-name', x_expand: true}));

                const pct = Math.max(0, Math.min(100, Math.round(sub.utilization_pct || 0)));
                top.add_child(new St.Label({
                    text: `$${Math.round(sub.monthly_usd || 0)}`,
                    style_class: 'unburn-sub-meta',
                }));
                const pctCls = pct >= 55 ? 'unburn-sub-pct-good' : (pct > 0 && pct < 35 ? 'unburn-sub-pct-bad' : 'unburn-sub-meta');
                top.add_child(new St.Label({text: `${pct}%`, style_class: pctCls}));
                card.add_child(top);

                const track = new St.Bin({style_class: 'unburn-track', x_expand: true, x_align: Clutter.ActorAlign.START});
                const barWidth = Math.max(pct > 0 ? 10 : 0, Math.round((pct / 100) * 256));
                const fillCls = pct >= 55 ? 'unburn-fill unburn-fill-good' : (pct > 0 && pct < 35 ? 'unburn-fill unburn-fill-bad' : 'unburn-fill');
                track.set_child(new St.Widget({style_class: fillCls, width: barWidth}));
                card.add_child(track);

                card.connect('button-press-event', () => {
                    this._openUrl(sub.manage_url || API_BASE);
                    return Clutter.EVENT_STOP;
                });
                this._root.add_child(card);
            }
        }

        // Bottom actions
        const actions = new St.BoxLayout({style: 'spacing: 8px;', x_expand: true});
        const rescanBtn = new St.Button({label: 'Rescan', style_class: 'unburn-btn', x_expand: true});
        rescanBtn.connect('clicked', () => this._triggerRescan());
        const dashBtn = new St.Button({label: 'Open', style_class: 'unburn-btn', x_expand: true});
        dashBtn.connect('clicked', () => this._openUrl(API_BASE));
        actions.add_child(rescanBtn);
        actions.add_child(dashBtn);
        this._root.add_child(actions);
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
        this._indicator = new UnburnIndicator();
        Main.panel.addToStatusArea(this.uuid, this._indicator);
    }

    disable() {
        if (this._indicator) {
            this._indicator.destroy();
            this._indicator = null;
        }
    }
}
