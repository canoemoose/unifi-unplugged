// The Snapshots page: old settings of a switch, to go back to.

function drawSnapshots(A) {
	var all = groupSwitches(A.data.status.switches).adopted, mac = A.page.mac;
	var s = all.find(function (s) { return s.mac === mac; }), snaps = A.data.snapshots;
	return [
		crumbs(A, 'Snapshots'),
		h('header', null, h('h2', null, 'Snapshots'),
			h('div', { class: 'upg-buttons upg-grow' }, all.map(function (o) {
				return h('span', { key: o.mac }, button(o.name, function () { A.go('snapshots/' + o.mac); }, { kind: o.mac === mac ? 'on' : '', pressed: String(o.mac === mac) }));
			})),
			s && h('div', { class: 'upg-buttons' }, button('Open switch', function () { A.go('switch/' + mac); }),
				button('Take snapshot...', function () { A.set({ dialog: { kind: 'snapshot', mac: mac, name: '' } }); }, { kind: 'primary', disabled: A.busy.take || A.down }))),
		!all.length && h('section', { key: 'none', class: 'upg-card' }, 'No adopted switches'),
		snaps && s && h('section', { key: 'list', class: 'upg-card' },
			!snaps.snapshots.length ? h('p', { key: 'none' }, 'None yet. Taken automatically on each apply.') :
				h('table', { key: 'table', class: 'upg-stack' },
					h('thead', null, h('tr', null, ['#', 'When', 'Reason', 'Changes since', ''].map(function (t) { return h('th', { key: t }, t); }))),
					h('tbody', null, snaps.snapshots.map(function (x) { return drawSnapshot(A, s, x); }))),
			h('p', { class: 'upg-weak' }, 'Keeps last 10 automatic and 5 manual per switch. Restore stages config for review before applying.'))
	];
}

function drawSnapshot(A, s, x) {
	var busy = A.busy['snap ' + x.seq];
	return h('tr', { key: x.seq },
		h('td', null, h('b', null, x.seq)),
		h('td', null, x.damaged ? '' : (x.clock_unsynced ? 'about ' : '') + when(x.time), x.clock_unsynced && h('small', { class: 'upg-amber' }, 'clock not set')),
		h('td', null, reasonText(x), x.name && h('small', null, 'Manual')),
		h('td', null, x.damaged ? 'Corrupt' : x.changes.length ?
			x.changes.map(function (c, i) { return h('div', { key: i }, c.text); }) : 'None'),
		h('td', null, h('div', { class: 'upg-buttons' },
			x.name && button('Delete...', function () { A.set({ dialog: { kind: 'remove', mac: s.mac, seq: x.seq, name: x.name } }); }, { disabled: busy || A.down }),
			!x.damaged && button('Restore...', function () { A.set({ dialog: { kind: 'restore', mac: s.mac, seq: x.seq, staged: s.staged, name: reasonText(x), switch: s.name } }); },
				{ disabled: busy || isSettling(s) || A.down }))));
}

function drawTakeSnapshot(A, d) {
	return {
		title: 'Take snapshot', yes: 'Take snapshot', wait: !d.name.trim(),
		body: [h('label', null, 'Name', h('input', { type: 'text', class: 'upg-in', maxlength: 32, placeholder: 'Show day', value: d.name, autocomplete: 'off',
			oninput: function (ev) {
				d.name = ev.target.value;
				A.draw();
			} })),
		h('p', { class: 'upg-weak' }, 'Saves applied config, excluding unsaved changes')],
		go: function () { A.act('take', 'snapshot_save', { mac: d.mac, name: d.name.trim() }); }
	};
}

function drawRestore(A, d) {
	return {
		title: 'Restore snapshot ' + d.seq + '?', yes: 'Stage',
		body: [h('p', null, 'Stages \u201c' + d.name + '\u201d on switch ' + d.switch + '. Not sent until applied.'),
			d.staged > 0 && h('p', { class: 'upg-amber' }, 'Replaces ' + plural(d.staged, 'unsaved change'))],
		go: function () {
			A.act('snap ' + d.seq, 'restore', { mac: d.mac, seq: d.seq }, { done: function () {
				A.keep = { kind: 'info', text: 'Snapshot ' + d.seq + ' staged', same: 'Snapshot ' + d.seq + ' matches current config' };
				A.go('switch/' + d.mac);
			} });
		}
	};
}
