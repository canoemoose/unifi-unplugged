// What the page knows and does. The views in the other files draw from it.
//
// host is the wrapper, the only part that knows which firmware's interface the
// page is in: kind ('gl' or 'luci'), call(method, args), path(), go(path),
// onPath(callback) and vlanLink (the address of the VLAN page).

var POLL = 3000, POLL_BUSY = 1000, PHONE = 640;

// What each page asks for.
var NEEDS = {
	switches: function () { return { status: {} }; },
	switch: function (page) { return { switch: { mac: page.mac } }; },
	snapshots: function (page) { return page.mac ? { status: {}, snapshots: { mac: page.mac } } : { status: {} }; },
	settings: function () { return { settings: {} }; }
};

// mount starts the page inside an element and returns a function that ends it.
function mount(box, host) {
	var doc = box.ownerDocument, win = doc.defaultView;
	var style = doc.createElement('style'), root = doc.createElement('div');
	style.textContent = CSS;
	root.className = 'upg upg-' + host.kind;
	box.appendChild(style);
	box.appendChild(root);

	var A = {
		host: host, root: root, page: parsePath(host.path()),
		data: null, // the replies, by method
		down: '', // why there is no answer, if there is none
		error: '', // why this page cannot be shown
		notice: null, busy: {}, draft: {}, dialog: null, menu: '', row: 0, list: {}, edit: '', editWidth: 0, refocus: '', matched: false,
		showChanges: false, mirror: null, narrow: false, noClock: false
	};
	var ended = false, timer = 0, turn = 0, at = 0, run = '', hadStaged = {}, seen = {}, greenOver = 0;
	var queue = Promise.resolve();

	// ---- drawing ----

	var drawing = false, again = false;
	A.draw = function () {
		// Taking away a field with the focus runs its blur handler, which
		// draws too. That one waits its turn.
		if (drawing) {
			again = true;
			return;
		}
		drawing = true;
		do {
			again = false;
			patch(root, ended ? [] : drawPage(A));
		} while (again);
		drawing = false;
	};
	A.set = function (what) {
		Object.assign(A, what);
		A.draw();
	};
	A.now = function () { return Math.round(Date.now() / 1000); };
	// clock is the router's clock as it is now, not when it was asked.
	A.clock = function () {
		var c = null;
		Object.keys(A.data || {}).forEach(function (k) { c = A.data[k].clock || c; });
		return c && { state: c.state, time: c.time + A.now() - at };
	};
	A.age = function () { return A.now() - at; };
	A.seen = function (mac) { return !!seen[mac]; };

	// ---- asking the daemon ----

	function ask(method, args) {
		return Promise.resolve().then(function () { return host.call(method, args); }).then(function (r) {
			return tidy(method, r);
		}, function () {
			return tidy(method, null);
		});
	}

	A.refresh = function () {
		var mine = ++turn, needs = NEEDS[A.page.name](A.page), names = Object.keys(needs);
		win.clearTimeout(timer);
		return Promise.all(names.map(function (m) { return ask(m, needs[m]); })).then(function (replies) {
			// Something else has begun since, so this may be out of date.
			if (ended || mine !== turn)
				return;
			take(names, replies);
			A.draw();
			timer = win.setTimeout(tick, soon() ? POLL_BUSY : POLL);
		});
	};

	function tick() {
		if (!doc.hidden)
			A.refresh();
	}

	function take(names, replies) {
		var bad = replies.find(function (r) { return r.error; });
		if (bad && bad.down) {
			A.down = bad.error;
			return;
		}
		A.down = '';
		A.error = bad ? bad.error : '';
		at = A.now();
		A.data = {};
		if (bad)
			return;
		names.forEach(function (m, i) {
			A.data[m] = replies[i];
			notice(replies[i]);
			// It was the right page once, so the router has been updated since.
			if (replies[i].version === VERSION)
				A.matched = true;
		});
		// The Snapshots page opens on the first switch.
		if (A.page.name === 'snapshots' && !A.page.mac) {
			var first = groupSwitches(A.data.status.switches).adopted[0];
			if (first)
				win.setTimeout(function () {
					if (!ended && A.page.name === 'snapshots' && !A.page.mac)
						host.go('snapshots/' + first.mac);
				}, 0);
		}
	}

	// notice watches for what happened since the last reply.
	function notice(r) {
		var all = r.switches || (r.switch ? [r.switch] : []);
		if (r.run && run && r.run !== run) {
			if (Object.keys(hadStaged).some(function (m) { return hadStaged[m]; }))
				A.notice = { kind: 'edit', text: 'The switch controller was restarted, so the unsaved changes were lost.' };
			hadStaged = {};
			seen = {};
		}
		run = r.run || run;
		all.forEach(function (s) {
			hadStaged[s.mac] = s.staged > 0;
			if (isSending(s)) {
				seen[s.mac] = true;
				greenOver = 0;
			} else if (s.change === 'applied' && seen[s.mac] && r.switch) {
				if (!greenOver)
					greenOver = Date.now() + 6000;
				else if (Date.now() > greenOver) {
					seen[s.mac] = false;
					greenOver = 0;
				}
			}
		});
	}

	function soon() {
		if (A.down || !A.data)
			return false;
		var d = A.data, all = d.status ? d.status.switches : d.switch ? [d.switch.switch] : [];
		return all.some(function (s) { return inProgress(s) || seen[s.mac]; });
	}

	// act sends one instruction. Its button shows that it is busy at once, and
	// until the page has the news from after it. They go one at a time, so that
	// Apply cannot overtake the edit made just before it.
	A.act = function (key, method, args, o) {
		o = o || {};
		A.busy[key] = true;
		A.notice = null;
		A.draw();
		var done = queue.then(function () {
			if (ended)
				return;
			turn++;
			return ask(method, args).then(function (r) {
				if (ended)
					return;
				if (r.confirm && !args.confirm)
					A.dialog = { kind: 'confirm', text: r.error, go: function () {
						A.act(key, method, Object.assign({}, args, { confirm: true }), o);
					} };
				else if (r.error)
					A.notice = { kind: 'bad', text: sentence(r.error) };
				else if (o.done)
					o.done();
				return A.refresh();
			});
		}).then(function () {
			delete A.busy[key];
			delete A.draft[key];
			if (!ended)
				A.draw();
		});
		queue = done;
		return done;
	};

	// stage adds one edit to the unsaved changes of the switch on the page.
	A.stage = function (key, edit) {
		return A.act(key, 'stage', { mac: A.page.mac, edit: edit });
	};

	// ---- moving around ----

	A.go = function (path) { host.go(path); };

	var stopPath = host.onPath(function () {
		var to = parsePath(host.path());
		if (to.name === A.page.name && to.mac === A.page.mac)
			return;
		Object.assign(A, { page: to, data: null, error: '', notice: A.keep || null, keep: null, dialog: null, menu: '', row: 0, edit: '',
			list: {}, showChanges: false, mirror: null });
		A.draw();
		if (root.scrollIntoView && root.getBoundingClientRect().top < 0)
			root.scrollIntoView();
		A.refresh();
	});

	function outside(ev) {
		if (A.menu && !(ev.target.closest && ev.target.closest('.upg-menu')))
			A.set({ menu: '' });
	}
	function escape(ev) {
		if (ev.key === 'Escape' && A.menu)
			A.set({ menu: '' });
	}
	function shown() {
		if (!doc.hidden)
			A.refresh();
	}
	// The page's own width counts, not the window's: GL has a menu beside it.
	function measure() {
		if (ended)
			return;
		var w = root.clientWidth || win.innerWidth, narrow = w < PHONE;
		root.classList.toggle('upg-narrow', narrow);
		if (narrow !== A.narrow)
			A.set({ narrow: narrow });
	}
	doc.addEventListener('click', outside);
	doc.addEventListener('keydown', escape);
	doc.addEventListener('visibilitychange', shown);
	win.addEventListener('resize', measure);
	var watch = win.ResizeObserver ? new win.ResizeObserver(function () { win.setTimeout(measure, 0); }) : null;
	if (watch)
		watch.observe(root);

	measure();
	A.draw();
	A.refresh();

	return function () {
		ended = true;
		win.clearTimeout(timer);
		stopPath();
		if (watch)
			watch.disconnect();
		doc.removeEventListener('click', outside);
		doc.removeEventListener('keydown', escape);
		doc.removeEventListener('visibilitychange', shown);
		win.removeEventListener('resize', measure);
		A.draw();
		root.remove();
		style.remove();
	};
}

// ---- the parts every page has ----

function drawPage(A) {
	var body = null, d = A.data;
	if (A.error)
		body = h('div', { key: 'error' }, crumbs(A, ''), note('bad', sentence(A.error)));
	else if (d)
		body = h('div', { key: A.page.name + A.page.mac, class: 'upg-page' + (A.down ? ' upg-stale' : '') }, {
			switches: drawSwitches, switch: drawSwitch, snapshots: drawSnapshots, settings: drawSettings
		}[A.page.name](A));
	else if (!A.down)
		body = h('p', { key: 'loading', class: 'upg-weak' }, 'Loading...');

	var version = d && Object.keys(d).map(function (k) { return d[k].version; }).find(Boolean);
	var clock = clockBanner(A.clock(), A.now());
	return [
		A.down && note('bad', [h('b', null, 'The switch controller is not answering.'), ' Trying again...' +
			(d ? ' What is below is from ' + duration(A.age()) + ' ago and may be wrong.' : '')]),
		version && version !== VERSION && note('info', A.matched ? 'The router was updated while this page was open. Reload to get the new page.' :
			'This page is version ' + VERSION + ', but the switch controller is version ' + version + '. If reloading does not help, one of the two packages was not updated: install both again.',
			button('Reload', function () { A.root.ownerDocument.defaultView.location.reload(); })),
		clock && !A.noClock && !A.down && note('edit', [h('b', null, 'The router\u2019s clock isn\u2019t set.'), ' ' + clock], [
			button('Not now', function () { A.set({ noClock: true }); }),
			setClockButton(A)
		]),
		A.notice && note(A.notice.kind, A.notice.text, button('\u00d7', function () { A.set({ notice: null }); }, { label: 'Close', kind: 'plain' })),
		body,
		A.dialog && drawDialog(A)
	];
}

function setClockButton(A) {
	return button(A.busy.clock ? 'Setting...' : 'Set from this device', function () {
		A.act('clock', 'set_clock', { time: A.now() });
	}, { kind: 'primary', disabled: A.busy.clock });
}

function crumbs(A, here) {
	return h('div', { class: 'upg-crumbs' }, link('Switches', function () { A.go(''); }), here && ' \u203a ' + here);
}

function link(text, go) {
	return h('button', { type: 'button', class: 'upg-link', onclick: go }, text);
}

// problems are about the router's VLANs, and say where to put them right.
function drawProblems(A, problems, gl) {
	var place = vlanPlace(A.host.kind, gl);
	return problems.map(function (p, i) {
		return h('div', { key: p.code + i }, note(p.blocks ? 'bad' : p.code === 'none-tagged' ? 'info' : 'edit', problemText(p, place), place.link && vlanLink(A)));
	});
}

function vlanLink(A) {
	return h('a', { class: 'upg-btn', href: A.host.vlanLink }, 'Edit VLANs');
}

// ---- dialogs ----

function drawDialog(A) {
	var d = A.dialog, parts = DIALOGS[d.kind](A, d);
	var close = function () { A.set({ dialog: null }); };
	return h('dialog', {
		key: 'dialog ' + d.kind, class: 'upg-dialog', 'aria-label': parts.title,
		onmount: function (el) {
			if (el.showModal)
				el.showModal();
			else
				el.setAttribute('open', '');
		},
		oncancel: function (ev) {
			ev.preventDefault();
			close();
		}
	},
	h('h3', null, parts.title), h('div', { class: 'upg-dialog-body' }, parts.body),
	h('div', { class: 'upg-buttons' }, button('Cancel', close), button(parts.yes, function () {
		A.dialog = null;
		parts.go();
		A.draw();
	}, { kind: parts.danger ? 'danger' : 'primary', disabled: parts.wait })));
}

var DIALOGS = {
	confirm: function (A, d) {
		return {
			title: 'Are you sure?', yes: 'Apply anyway', danger: true, go: d.go,
			body: [h('p', null, confirmText(d.text)),
				h('p', null, 'If a switch drops offline afterwards, change this back and apply. If it still does not return, factory-reset that switch and adopt it again: its saved settings go back out.')]
		};
	},
	reboot: function (A, d) {
		return {
			title: 'Reboot ' + d.name + '?', yes: 'Reboot',
			body: h('p', null, 'Everything plugged into it loses its connection for about 10 seconds. The switch reports back after about 15.'),
			go: function () { A.act('reboot', 'reboot', { mac: d.mac }); }
		};
	},
	forget: function (A, d) {
		return {
			title: 'Forget ' + d.name + '?', yes: 'Forget', danger: true,
			body: [h('p', null, 'This deletes its settings, its snapshots and the key that manages it.'),
				h('p', null, 'The switch itself keeps working with its last settings. To manage it again it needs a factory reset.')],
			go: function () { A.act('forget ' + d.mac, 'forget', { mac: d.mac }); }
		};
	},
	adopt: drawAdopt,
	snapshot: drawTakeSnapshot,
	restore: drawRestore,
	remove: function (A, d) {
		return {
			title: 'Delete \u201c' + d.name + '\u201d?', yes: 'Delete', danger: true,
			body: h('p', null, 'The snapshot is gone for good. The switch is not changed.'),
			go: function () { A.act('snap ' + d.seq, 'snapshot_delete', { mac: d.mac, seq: d.seq }); }
		};
	}
};
