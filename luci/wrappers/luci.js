// The page inside LuCI, under Network.

var METHODS = {
	status: [], switch: ['mac'], settings: [], snapshots: ['mac'], firmware: [],
	stage: ['mac', 'edit'], discard: ['mac'], apply: ['mac', 'confirm'], revert: ['mac'], restore: ['mac', 'seq'],
	adopt: ['mac', 'name', 'copy_from'], forget: ['mac', 'force'], rename: ['mac', 'name'], led: ['mac', 'on'], locate: ['mac', 'on'],
	reboot: ['mac'], factory_reset: ['mac'], reset_all: [], forget_all: [], snapshot_save: ['mac', 'name'], snapshot_delete: ['mac', 'seq'], set_clock: ['time'], set_log_level: ['level'],
	upgrade: ['mac', 'version'], upgrade_all: [], firmware_check: [], firmware_get: ['model', 'version'], firmware_delete: ['model', 'version'],
	firmware_upload: ['model', 'offset', 'data', 'last']
};
var calls = {};
Object.keys(METHODS).forEach(function (m) {
	calls[m] = rpc.declare({ object: '@ID@', method: m, params: METHODS[m], reject: true });
});

var host = {
	kind: 'luci',
	vlanLink: L.url('admin/network/network'),
	logLink: L.url('admin/status/logs'),
	call: function (method, args) {
		return calls[method].apply(null, METHODS[method].map(function (k) { return args[k]; }));
	},
	// The part after the # says which page, so Back and reload work.
	path: function () {
		try {
			return decodeURIComponent(window.location.hash.slice(1));
		} catch (e) {
			return '';
		}
	},
	go: function (path) { window.location.hash = path; },
	replace: function (path) { window.location.replace('#' + path); },
	onPath: function (f) {
		window.addEventListener('hashchange', f);
		return function () { window.removeEventListener('hashchange', f); };
	}
};

return view.extend({
	render: function () {
		var box = document.createElement('div');
		App.mount(box, host);
		return box;
	},
	// Apply and Save here are the page's own, not LuCI's.
	handleSave: null,
	handleSaveApply: null,
	handleReset: null
});
