// What the page knows and does. The views in the other files draw from it.
//
// host is the wrapper, the only part that knows which firmware's interface the
// page is in: kind ('gl' or 'luci'), call(method, args), path(), go(path),
// replace(path) (the same, but Back does not return to where it was), onPath(callback) and vlanLink (the address of the VLAN page).

var POLL = 3000, POLL_BUSY = 1000, PHONE = 640;

// What each page asks for.
var NEEDS = {
	switches: function () { return { status: {} }; },
	switch: function (page) { return { switch: { mac: page.mac } }; },
	snapshots: function (page) { return page.mac ? { status: {}, snapshots: { mac: page.mac } } : { status: {} }; },
	settings: function () { return { settings: {}, firmware: {} }; }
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
		fwNote: null, // the same as notice, in the Firmware card, which is far down its page
		notice: null, busy: {}, draft: {}, dialog: null, menu: '', row: 0, list: {}, edit: '', editWidth: 0, refocus: '', matched: false,
		showChanges: false, mirror: null, narrow: false, noClock: false
	};
	var ended = false, timer = 0, turn = 0, at = 0, run = '', hadStaged = {}, seen = {}, upgrading = {}, fwBusy = false, greenOver = 0;
	var queue = Promise.resolve();

	// ---- drawing ----

	var drawing = false, again = false, opener = null, wasOpen = false;
	A.draw = function () {
		// Taking away a field with the focus runs its blur handler, which
		// draws too. That one waits its turn.
		if (drawing) {
			again = true;
			return;
		}
		drawing = true;
		// Whoever closes a dialog or a menu goes on from where they opened it.
		var open = !!(A.dialog || A.menu);
		if (open && !wasOpen)
			opener = doc.activeElement;
		try {
			do {
				again = false;
				patch(root, ended ? [] : drawPage(A));
			} while (again);
		} finally {
			drawing = false;
		}
		if (!open && wasOpen && opener && opener.isConnected && doc.activeElement === doc.body)
			opener.focus();
		wasOpen = open;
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
		return c && { state: c.state, rtc: c.rtc, time: c.time + A.now() - at };
	};
	A.age = function () { return A.now() - at; };
	A.seen = function (mac) { return !!seen[mac]; };

	// ---- asking the daemon ----

	function ask(method, args) {
		return Promise.resolve().then(function () { return host.call(method, args); }).then(function (r) {
			return tidy(method, r);
		}).catch(function () {
			return tidy(method, null);
		});
	}

	A.ask = ask;

	A.refresh = function () {
		var mine = ++turn, needs = NEEDS[A.page.name](A.page), names = Object.keys(needs);
		win.clearTimeout(timer);
		return Promise.all(names.map(function (m) { return ask(m, needs[m]); })).then(function (replies) {
			// Something else has begun since, so this may be out of date.
			if (ended || mine !== turn)
				return;
			timer = win.setTimeout(tick, POLL);
			take(names, replies);
			if (soon()) {
				win.clearTimeout(timer);
				timer = win.setTimeout(tick, POLL_BUSY);
			}
			A.draw();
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
			if (m === 'firmware')
				firmwareNews(replies[i]);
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
						host.replace('snapshots/' + first.mac);
				}, 0);
		}
	}

	// The router remembers why its last check or download failed. That is only
	// news to a page that saw it under way.
	function firmwareNews(f) {
		if (isFetching(f))
			fwBusy = true;
		else if (fwBusy) {
			fwBusy = false;
			A.fwNote = f.failed ? { kind: 'bad', text: sentence(f.failed) } : null;
		}
	}

	// notice watches for what happened since the last reply.
	function notice(r) {
		var all = r.switches || (r.switch ? [r.switch] : []);
		if (r.run && run && r.run !== run) {
			if (Object.keys(hadStaged).some(function (m) { return hadStaged[m]; }))
				A.notice = { kind: 'edit', text: 'Controller restarted. Unsaved changes were lost.' };
			hadStaged = {};
			seen = {};
		}
		run = r.run || run;
		all.forEach(function (s) {
			hadStaged[s.mac] = s.staged > 0;
			if (isUpgrading(s))
				upgrading[s.mac] = true;
			else if (upgrading[s.mac]) {
				delete upgrading[s.mac];
				if (s.upgrade && s.upgrade.step === 'done')
					A.notice = { kind: 'good', text: '\u2713 Switch ' + s.name + ' on firmware ' + s.upgrade.version };
			}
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
		if (A.data.settings && A.data.settings.saved.list.some(function (s) { return s.result === 'waiting' || s.state === 'resetting' || isUpdating(s); }))
			return true;
		if (A.data.firmware && isFetching(A.data.firmware))
			return true;
		var d = A.data, all = d.status ? d.status.switches : d.switch ? [d.switch.switch] : [];
		return all.some(function (s) { return inProgress(s) || seen[s.mac]; });
	}

	// act sends one instruction. Its button shows that it is busy at once, and
	// until the page has the news from after it. They go one at a time, so that
	// Apply cannot overtake the edit made just before it.
	A.act = function (key, method, args, o) {
		o = o || {};
		// Another page has its own busy, draft and page. Of two with the same key,
		// the last one says when it is over.
		var page = A.page, busy = A.busy, draft = A.draft, me = busy[key] = {};
		A.notice = A.fwNote = null;
		A.draw();
		var done = queue.then(function () {
			if (ended)
				return;
			turn++;
			return ask(method, args).then(function (r) {
				if (ended)
					return;
				if (r.confirm && !args.confirm && page === A.page)
					A.dialog = { kind: 'confirm', text: r.error, go: function () {
						A.act(key, method, Object.assign({}, args, { confirm: true }), o);
					} };
				else if (r.error)
					A.notice = { kind: 'bad', text: sentence(r.error) };
				else if (method === 'firmware_check' || method === 'firmware_get')
					fwBusy = true; // it may have ended before the next reply
				else if (o.done && page === A.page)
					o.done();
				return A.refresh();
			});
		}).finally(function () {
			if (busy[key] === me) {
				delete busy[key];
				delete draft[key];
			}
			if (!ended)
				A.draw();
		});
		queue = done.catch(function () {});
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
		Object.assign(A, { page: to, data: null, error: '', notice: A.keep || null, keep: null, fwNote: null, dialog: null, menu: '', row: 0, edit: '',
			list: {}, showChanges: false, mirror: null, busy: A.busy.upload ? { upload: A.busy.upload } : {}, draft: {} });
		fwBusy = false;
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

// Above the breadcrumb is what concerns the controller, and below it what concerns
// the page. The page of all switches has no breadcrumb, so there it all goes on top.

function drawPage(A) {
	var body = null, d = A.data;
	// Said once, when the switch's page first knows. A later Discard must not change it.
	if (A.notice && A.notice.same && d && d.switch) {
		if (!d.switch.staged)
			A.notice.text = A.notice.same;
		A.notice.same = '';
	}
	if (A.error)
		body = h('div', { key: 'error' }, top(A, ''), h('div', { key: 'why' }, note('bad', sentence(A.error))));
	else if (d)
		body = h('div', { key: A.page.name + A.page.mac, class: 'upg-page' + (A.down ? ' upg-stale' : '') }, {
			switches: drawSwitches, switch: drawSwitch, snapshots: drawSnapshots, settings: drawSettings
		}[A.page.name](A));
	else if (!A.down)
		body = h('p', { key: 'loading', class: 'upg-weak' }, 'Loading...');

	var version = d && Object.keys(d).map(function (k) { return d[k].version; }).find(Boolean);
	var clock = clockBanner(A.clock(), A.now());
	return [
		A.down && note('bad', [h('b', null, 'Controller not responding, retrying.'),
			// Hidden, or a screen reader reads it all out at each change.
			d ? h('span', { 'aria-hidden': 'true' }, ' Data ' + duration(A.age()) + ' old.') : '']),
		version && version !== VERSION && note('info', A.matched ? 'Package updated. Reload page.' :
			'Version mismatch: page ' + VERSION + ', controller ' + version + '. Reload, or reinstall both packages.',
			button('Reload', function () { A.root.ownerDocument.defaultView.location.reload(); })),
		clock && !A.noClock && !A.down && note('edit', [h('b', null, 'Router clock not set.'), ' ' + clock], [
			button('Not now', function () { A.set({ noClock: true }); }),
			setClockButton(A)
		]),
		d && !A.error && A.page.name === 'switches' && result(A),
		body,
		A.dialog && drawDialog(A)
	];
}

function setClockButton(A) {
	return button(A.busy.clock ? 'Setting...' : 'Set from this device', function () {
		A.act('clock', 'set_clock', { time: A.now() });
	}, { kind: 'primary', disabled: A.busy.clock });
}

// top is the breadcrumb, with the result of the last action below it.
function top(A, here) {
	return [
		h('div', { class: 'upg-crumbs' }, link('Switches', function () { A.go(''); }), here && ' \u203a ' + here),
		A.notice && h('div', { key: 'result' }, result(A))
	];
}

function result(A) {
	return closable(A.notice, function () { A.set({ notice: null }); });
}

function closable(n, close) {
	return n && note(n.kind, n.text, button('\u00d7', close, { label: 'Close', kind: 'plain' }));
}

function link(text, go) {
	return h('button', { type: 'button', class: 'upg-link', onclick: go }, text);
}

// problems are about the router's VLANs, and say where to put them right.
// Having no other VLANs is not a problem: the places that show VLANs say so.
function drawProblems(A, table, gl, noLink) {
	var place = vlanPlace(A.host.kind, gl);
	return table.problems.filter(function (p) { return p.code !== 'none-tagged'; }).map(function (p, i) {
		return h('div', { key: p.code + i }, note(p.blocks ? 'bad' : 'edit', problemText(p, place), !noLink && place.link && vlanLink(A)));
	});
}

// Switches that went quiet after a change to the port they are behind.
function drawLost(A, s) {
	var key = 'revert ' + s.mac;
	return s.lost && h('div', { key: 'lost ' + s.mac }, note('bad', s.lost.map(function (l) {
		return h('div', null, h('b', null, 'Switch ' + l.name), ' offline since change to switch ' + s.name + ' port ' + l.port);
	}), button(A.busy[key] || isSending(s) ? 'Reverting...' : 'Revert', function () {
		A.act(key, 'revert', { mac: s.mac });
	}, { kind: 'primary', disabled: A.busy[key] || isSending(s) || !s.online || A.down })));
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

var OPEN = 'Any UniFi controller on network can then adopt it.';

// savedList is every switch as it is now, not as when the dialog opened.
function savedList(A, d) {
	return A.data && A.data.settings ? A.data.settings.saved.list : d.list;
}

function allDialog(A, d, method, title, yes, text) {
	var all = savedList(A, d), online = all.filter(function (s) { return s.state === 'online'; }).length;
	var offline = all.filter(function (s) { return s.state === 'offline'; }).map(function (s) { return s.name; });
	return {
		title: title, yes: yes, danger: true,
		body: [online > 0 && h('p', null, 'Factory resets ' + plural(online, 'online switch', 'online switches') + '. Drops all ports for about 30 s.'),
			h('p', null, text),
			offline.length > 0 && h('p', null, 'Offline, skipped: ' + offline.join(', ')),
			online > 0 && h('p', null, OPEN)],
		go: function () { A.act(method, method, {}); }
	};
}

var DIALOGS = {
	confirm: function (A, d) {
		return {
			title: 'Confirm change', yes: 'Apply anyway', danger: true, go: d.go,
			body: [h('p', null, confirmText(d.text)),
				h('p', null, 'To recover: revert and apply, or factory reset and re-adopt (restores config).')]
		};
	},
	reboot: function (A, d) {
		return {
			title: 'Reboot switch ' + d.name + '?', yes: 'Reboot',
			body: h('p', null, 'Drops all ports for about 10 s'),
			go: function () { A.act('reboot', 'reboot', { mac: d.mac }); }
		};
	},
	reset: function (A, d) {
		return {
			title: 'Factory reset switch ' + d.name + '?', yes: 'Factory reset', danger: true,
			body: [h('p', null, 'Drops all ports for about 30 s. Saved config kept, restored on re-adoption.'), h('p', null, OPEN)],
			go: function () { A.act('reset', 'factory_reset', { mac: d.mac }, { done: function () { if (!d.stay) A.go(''); } }); }
		};
	},
	reset_all: function (A, d) {
		return allDialog(A, d, 'reset_all', 'Factory reset all switches?', 'Reset all', 'Saved config kept, restored on re-adoption.');
	},
	forget_all: function (A, d) {
		return allDialog(A, d, 'forget_all', 'Forget all switches?', 'Forget all', 'Deletes saved config and snapshots. Cannot be undone.');
	},
	forget: function (A, d) {
		return {
			title: 'Forget switch ' + d.name + '?', yes: 'Forget', danger: true,
			body: d.offline ? [h('p', null, 'Deletes saved config, snapshots and management key. Cannot be undone.'),
				h('p', null, 'Switch offline: keeps running current config. Factory reset by button needed before re-adoption.')] :
				d.waiting ? h('p', null, 'Deletes saved config and snapshots. Cannot be undone.') :
				[h('p', null, 'Factory resets switch, and deletes saved config and snapshots. Drops all ports for about 30 s. Cannot be undone.'), h('p', null, OPEN)],
			go: function () { A.act('forget ' + d.mac, 'forget', { mac: d.mac, force: !!d.offline }, { done: function () { if (!d.stay) A.go(''); } }); }
		};
	},
	install: drawInstall,
	update: drawUpdate,
	update_all: drawUpdateAll,
	delete_firmware: function (A, d) {
		return {
			title: 'Delete firmware ' + d.version + ' from router?', yes: 'Delete', danger: true,
			body: h('p', null, 'Switches keep their firmware. Can be downloaded again.'),
			go: function () { A.act('fw ' + d.version, 'firmware_delete', { model: d.model, version: d.version }); }
		};
	},
	adopt: drawAdopt,
	snapshot: drawTakeSnapshot,
	restore: drawRestore,
	remove: function (A, d) {
		return {
			title: 'Delete \u201c' + d.name + '\u201d?', yes: 'Delete', danger: true,
			body: h('p', null, 'Cannot be undone'),
			go: function () { A.act('snap ' + d.seq, 'snapshot_delete', { mac: d.mac, seq: d.seq }); }
		};
	}
};
