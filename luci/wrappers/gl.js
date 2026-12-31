	// The page inside GL's own interface. GL runs this file with eval, so it is
	// one expression, and its value is a Vue component.
	var stop = null, path = '', changed = null;
	function go(p) {
		path = p;
		if (changed)
			changed();
	}
	var host = {
		kind: 'gl',
		vlanLink: '#/vlan',
		logLink: '#/logview',
		call: function (method, args) {
			// GL's code puts in the login. Without isCancel it would drop the
			// answer, and never say so, when another page is opened.
			return window.$request('call', ['sid', '@NAME@', method, args], { timeout: 20000, isCancel: false, ignoreCoreErrTips: true });
		},
		// GL's menu owns the address, so the page within is only kept here.
		path: function () { return path; },
		go: go,
		replace: go,
		onPath: function (f) {
			changed = f;
			return function () { changed = null; };
		}
	};
	return {
		name: '@NAME@',
		render: function (h) { return h('div'); },
		mounted: function () { stop = App.mount(this.$el, host); },
		beforeDestroy: function () {
			if (stop)
				stop();
			stop = null;
		}
	};
