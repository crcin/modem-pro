'use strict';
'require view';

/*
 * 5G 终端 → 设备中心
 *
 * 为什么是 iframe：modemd 自带的那套网页（默认 :9527）才是完整的 ——
 * 信号曲线、短信、锁频段/锁小区、USSD、AT 调试、USB 模式切换全在里面，
 * 而且它自己也认 LuCI 的登录会话（/api/version 的 luci_auth: true），
 * 所以嵌进来不用二次登录。
 *
 * 本文件补的是上游缺的那一块：menu.d/luci-app-modemd.json 把
 * admin/modemd/overview 声明成 "type": "view"、path "modemd/overview"，
 * 但包里既没有 www/luci-static/resources/view/modemd/*.js，也没有
 * usr/lib/lua/luci/view/modemd/*.htm ⇒ 菜单点进去是空的。
 */

return view.extend({
	render: function() {
		var host = (window.location.hostname || '192.168.1.1');
		var url  = 'http://' + host + ':9527/';

		return E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, [ _('5G Terminal · Device Center') ]),
			E('div', { 'class': 'cbi-map-descr' }, [
				_('This page embeds the modem daemon web UI. '),
				E('a', { 'href': url, 'target': '_blank', 'rel': 'noopener' }, [
					_('Open in a new tab')
				])
			]),
			E('iframe', {
				'src': url,
				'style': 'width:100%;height:calc(100vh - 210px);min-height:600px;' +
					'border:0;border-radius:6px;background:#111',
				'referrerpolicy': 'same-origin'
			})
		]);
	},

	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
