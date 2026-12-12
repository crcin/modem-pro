'use strict';
'require view';
'require rpc';
'require ui';

/*
 * 5G 终端 → 服务控制
 *
 * 只做 modemd 的启停/自启，数据全走 ubus：
 *   luci.getInitList  —— 服务名、是否运行、是否开机自启（ACL 已放行）
 *   service.list      —— 实际实例（运行中才有）
 *   luci.setInitAction—— start / stop / restart / enable / disable
 * 不用 fs.exec 调 /etc/init.d/modemd：那要额外的 exec 权限，ubus 这套权限包里已经有了。
 */

var callInitList = rpc.declare({
	object: 'luci',
	method: 'getInitList',
	expect: { '': {} }
});

var callServiceList = rpc.declare({
	object: 'service',
	method: 'list',
	params: [ 'name' ],
	expect: { '': {} }
});

var callInitAction = rpc.declare({
	object: 'luci',
	method: 'setInitAction',
	params: [ 'name', 'action' ],
	expect: { result: false }
});

var NAME = 'modemd';

return view.extend({
	load: function() {
		return Promise.all([
			callInitList(),
			callServiceList(NAME)
		]);
	},

	run: function(action, label) {
		return function(ev) {
			ev.preventDefault();

			ui.showModal(label, [
				E('p', { 'class': 'spinning' }, [ label ])
			]);

			return callInitAction(NAME, action).then(function() {
				ui.hideModal();
				window.setTimeout(function() { window.location.reload(); }, 800);
			}, function(err) {
				ui.hideModal();
				ui.addNotification(null, E('p', {}, [
					_('Failed: %s').format(err && err.message ? err.message : String(err))
				]), 'danger');
			});
		};
	},

	render: function(data) {
		var inits    = (data && data[0]) || {};
		var services = (data && data[1]) || {};
		var init     = inits[NAME] || {};
		var svc      = services[NAME] || {};
		var running  = (init.running === true) ||
			(svc.instances && Object.keys(svc.instances).length > 0);
		var enabled  = (init.enabled === true);

		function badge(on, textOn, textOff) {
			return E('span', {
				'class': on ? 'ifacebadge ifacebadge-active' : 'ifacebadge'
			}, [ on ? textOn : textOff ]);
		}

		var buttons = running
			? [
				E('button', { 'class': 'cbi-button cbi-button-reset', 'click': this.run('restart', _('Restarting…')) }, [ _('Restart') ]),
				E('button', { 'class': 'cbi-button cbi-button-negative', 'click': this.run('stop', _('Stopping…')) }, [ _('Stop') ])
			]
			: [
				E('button', { 'class': 'cbi-button cbi-button-apply', 'click': this.run('start', _('Starting…')) }, [ _('Start') ])
			];

		buttons.push(
			enabled
				? E('button', { 'class': 'cbi-button', 'click': this.run('disable', _('Disabling…')) }, [ _('Disable autostart') ])
				: E('button', { 'class': 'cbi-button cbi-button-positive', 'click': this.run('enable', _('Enabling…')) }, [ _('Enable autostart') ])
		);

		return E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, [ _('5G Terminal · Service Control') ]),

			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, [ _('modemd') ]),
				E('div', { 'class': 'cbi-value' }, [
					E('label', { 'class': 'cbi-value-title' }, [ _('Status') ]),
					E('div', { 'class': 'cbi-value-field' }, [
						badge(running, _('Running'), _('Stopped'))
					])
				]),
				E('div', { 'class': 'cbi-value' }, [
					E('label', { 'class': 'cbi-value-title' }, [ _('Autostart') ]),
					E('div', { 'class': 'cbi-value-field' }, [
						badge(enabled, _('Enabled'), _('Disabled'))
					])
				]),
				E('div', { 'class': 'cbi-value' }, [
					E('div', { 'class': 'cbi-value-field' }, buttons)
				])
			]),

			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, [ _('Web UI') ]),
				E('div', { 'class': 'cbi-value' }, [
					E('div', { 'class': 'cbi-value-field' }, [
						E('a', {
							'href': 'http://' + (window.location.hostname || '192.168.1.1') + ':9527/',
							'target': '_blank',
							'rel': 'noopener'
						}, [ _('Open the device center') ])
					])
				])
			]),

			E('div', { 'class': 'cbi-section' }, [
				E('p', { 'class': 'cbi-section-descr' }, [
					_('Config file: /etc/modemd/config.toml — log: /var/log/modemd.log — API port: 9527')
				])
			])
		]);
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
