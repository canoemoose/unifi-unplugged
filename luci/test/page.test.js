// The pages themselves, in both wrappers, with what the real daemon answers.
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { MAC, reply, settle, open, both, files } = require('./harness');

const A = 'switch/' + MAC.a;
const answers = (o = {}) => ({ status: reply('status'), switch: reply('switch'), snapshots: reply('snapshots'), settings: reply('settings'), firmware: reply('firmware'), ...o });
// later is an answer that the test holds back until it says go.
const later = () => {
	let go;
	const wait = new Promise(r => { go = r; });
	return { wait, go };
};

// ---- every page draws ----

both(test, 'every page draws from every saved reply', async kind => {
	for (const width of [1200, 390]) {
		for (const s of ['status', 'status-none', 'status-reset']) {
			const p = await open(kind, answers({ status: reply(s) }), { width });
			assert.match(p.text(), /Switches/);
			assert.ok(!/undefined|NaN|\[object/.test(p.text()), p.text());
			p.end();
		}
		for (const s of ['', '-new', '-offline', '-staged', '-sending', '-failed', '-blocked', '-upgrading', '-upgrade-failed', '-mixed', '-unknown', '-long']) {
			const p = await open(kind, answers({ switch: reply('switch' + s) }), { width, path: A });
			assert.match(p.text(), /Port mirroring/, s);
			if (width === 390)
				for (const row of p.all('.upg-row-top')) {
					row.click();
					await settle();
					assert.equal(p.all('.upg-row-body').length, 1, 'one row is open at a time');
					assert.ok(!/undefined|NaN|\[object/.test(p.text()), p.text());
				}
			else
				assert.equal(p.all('.upg-port').length, 5);
			assert.ok(!/undefined|NaN|\[object/.test(p.text()), p.text());
			p.end();
		}
		for (const path of ['snapshots', 'settings']) {
			const p = await open(kind, answers(), { width, path });
			assert.ok(!/undefined|NaN|\[object/.test(p.text()), p.text());
			assert.match(p.text(), path === 'settings' ? /Router clock/ : /Show day/);
			p.end();
		}
	}
});

both(test, 'no switches', async kind => {
	const p = await open(kind, { status: reply('status-none') });
	assert.match(p.text(), /No switches yet/);
	assert.equal(p.button('Snapshots'), undefined);
	p.end();
});

both(test, 'a hostname holding HTML is plain text', async kind => {
	const p = await open(kind, answers(), { path: A });
	await p.press('+2 more');
	assert.match(p.text(), /<img\/src=x\/onerror=alert\(1\)>/);
	assert.equal(p.all('img').length, 0);
	p.end();
});

both(test, 'names people give can hold HTML too', async kind => {
	const evil = '<b onclick=x>"\'&amp;';
	const s = reply('status'), v = reply('switch-staged');
	s.switches.forEach(x => { x.name = evil; x.warnings = [evil]; });
	s.networks[1].name = evil;
	v.switch.name = evil;
	v.switch.warnings = [evil];
	v.config.ports.concat(v.staged.config.ports).forEach(x => { x.name = evil; });
	v.vlans.networks[1].name = evil;
	v.staged.changes[0].text = v.cautions[0].text = evil;
	for (const path of ['', 'snapshots']) {
		const p = await open(kind, answers({ status: s, switch: v }), { path });
		assert.equal(p.all('[onclick]').length, 0);
		assert.ok(p.all('.upg b').every(b => b.attributes.length === 0 || b.className), 'a name became an element');
		p.end();
	}
	const p = await open(kind, answers({ switch: v }), { path: A });
	await p.press('Show changes');
	assert.equal(p.all('[onclick]').length, 0);
	assert.ok(p.text().includes(evil));
	p.end();
});

// ---- the daemon does not answer ----

both(test, 'the daemon is not answering', async kind => {
	for (const down of [reply('down'), () => { throw new Error('network'); }]) {
		let p = await open(kind, { status: down });
		assert.match(p.text(), /not responding, retrying/);
		assert.ok(!/Loading/.test(p.text()));
		p.answers.status = reply('status');
		await p.refresh();
		assert.ok(p.card(MAC.a));
		assert.ok(!/not responding/.test(p.text()));

		// Old data is never shown as if it were current.
		p.answers.status = down;
		await p.refresh();
		assert.match(p.text(), /not responding.*Data .* old/);
		assert.equal(p.all('.upg-stale').length, 1);
		assert.ok(!/Online|checked in/.test(p.text()), p.text());
		assert.ok(p.button('Locate').disabled);
		p.end();
	}
});

both(test, 'a switch that has gone', async kind => {
	const p = await open(kind, answers(), { path: A });
	p.answers.switch = reply('not-adopted');
	await p.refresh();
	assert.match(p.text(), /not adopted/i);
	await p.press('Switches');
	assert.ok(p.card(MAC.b));
	p.end();
});

// ---- a refresh leaves people alone ----

both(test, 'a refresh leaves the text, focus, menu and open row alone', async kind => {
	for (const width of [1200, 390]) {
		const p = await open(kind, answers(), { path: A, width });
		if (width === 390)
			p.all('.upg-row-top')[1].click();
		await settle();
		const f = width === 390 ? p.field('Name of port 2') : await p.edit('Name of port 2');
		await p.type(f, 'Front of ho');
		f.setSelectionRange(5, 5);
		p.answers.switch = reply('switch-staged'); // somebody else is at it too
		p.answers.switch.staged.config.ports[1].name = 'Other';
		await p.refresh();
		assert.equal(p.field('Name of port 2'), f, 'the field was replaced');
		assert.equal(p.document.activeElement, f);
		assert.equal(f.value, 'Front of ho');
		assert.equal(f.selectionStart, 5);
		await p.key(f, 'Escape');
		await settle();
		assert.equal(p.sent('stage').length, 0, 'Escape saved it');
		assert.equal(width === 390 ? f.value : p.text(p.named('Name of port 2')), 'Other');
		if (width === 1200)
			assert.equal(p.document.activeElement, p.named('Name of port 2'), 'the keyboard lost its place');

		if (width === 1200) {
			await p.press('More for port 3');
			await p.refresh();
			assert.equal(p.all('.upg-pop').length, 1, 'the menu closed');
			p.document.body.click();
			await settle();
			assert.equal(p.all('.upg-pop').length, 0);
			// A list that is open must not change under the pointer.
			const v = p.field('VLAN of port 3');
			v.dispatchEvent(new p.window.MouseEvent('mousedown', { bubbles: true }));
			const was = v.innerHTML;
			p.answers.switch = reply('switch');
			p.answers.switch.vlans.networks.pop();
			await p.refresh();
			assert.equal(v.innerHTML, was);
			v.dispatchEvent(new p.window.Event('blur'));
			await settle();
			assert.notEqual(v.innerHTML, was);
		} else
			assert.equal(p.all('.upg-row-body').length, 1);
		p.end();
	}
});

both(test, 'an answer from before an edit is not shown after it', async kind => {
	const p = await open(kind, answers(), { path: A });
	const slow = later(), old = reply('switch');
	p.answers.switch = async () => { await slow.wait; return old; };
	await p.refresh();
	p.answers.switch = reply('switch-staged');
	await p.pick(p.field('VLAN of port 2'), 30);
	assert.equal(p.field('VLAN of port 2').value, '30');
	slow.go();
	await settle();
	assert.equal(p.field('VLAN of port 2').value, '30');
	p.end();
});

// ---- Switches and Adopt ----

both(test, 'adopting', async kind => {
	const p = await open(kind, answers());
	await p.press('Adopt...');
	assert.match(p.text(p.one('dialog')), /all ports trunk/);
	await p.press('Cancel');
	assert.equal(p.all('dialog').length, 0);
	assert.equal(p.sent('adopt').length, 0);

	await p.press('Adopt...');
	const d = p.one('dialog');
	await p.type(d.querySelector('input[type=text]'), ' Flex-D ');
	const radio = d.querySelectorAll('input[type=radio]')[1];
	radio.click();
	await settle();
	await p.refresh();
	assert.equal(d.querySelector('input[type=text]').value, ' Flex-D ');
	await p.pick(p.field('Switch to copy'), MAC.b);
	const wait = later();
	p.answers.adopt = async () => { await wait.wait; return {}; };
	await p.press('Adopt', p.one('dialog'));
	assert.ok(p.button('Adopting...').disabled, 'nothing shows that it has begun');
	wait.go();
	await settle();
	assert.deepEqual(p.sent('adopt'), [{ mac: MAC.d, name: 'Flex-D', copy_from: MAC.b }]);
	p.end();
});

both(test, 'a reset switch gets its settings back', async kind => {
	const p = await open(kind, answers({ status: reply('status-reset') }));
	const mine = p.all('.upg-wait').find(w => /was reset/.test(p.text(w)));
	await p.press('Adopt...', mine);
	assert.match(p.text(p.one('dialog')), /Saved config found/);
	assert.equal(p.all('dialog input[type=radio]').length, 0);
	await p.press('Adopt', p.one('dialog'));
	assert.deepEqual(p.sent('adopt'), [{ mac: MAC.b, name: '', copy_from: '' }]);
	p.end();
});

both(test, 'the cards', async kind => {
	const p = await open(kind, answers());
	const off = p.card(MAC.c), on = p.card(MAC.a);
	assert.ok(p.button('Locate', off).disabled);
	assert.equal(p.button('Forget...', on), undefined, 'a switch that is online can be forgotten');
	await p.press('Forget...', off);
	await p.press('Forget', p.one('dialog'));
	assert.deepEqual(p.sent('forget'), [{ mac: MAC.c, force: true }]);
	await p.press('Locate', on);
	assert.deepEqual(p.sent('locate'), [{ mac: MAC.a, on: true }]);
	await p.press('Open', on);
	assert.match(p.text(), /Connected devices/);
	p.end();
});

both(test, 'the name of a switch', async kind => {
	const p = await open(kind, answers());
	const what = 'Switch name';
	let f = await p.edit(what, p.card(MAC.a));
	await p.leave(f);
	assert.equal(p.sent('rename').length, 0, 'saved without a change');
	assert.equal(p.all('.upg-cards input').length, 0, 'the field stayed');
	f = await p.edit(what, p.card(MAC.a));
	await p.type(f, 'Stage left');
	p.answers.rename = () => {
		p.answers.status.switches[0].name = 'Stage left';
		return {};
	};
	await p.key(f, 'Enter');
	assert.deepEqual(p.sent('rename'), [{ mac: MAC.a, name: 'Stage left' }]);
	assert.match(p.text(p.card(MAC.a)), /Saved/);

	p.answers.rename = { error: 'the name is bad' };
	f = await p.edit(what, p.card(MAC.a));
	await p.type(f, 'x');
	await p.leave(f);
	assert.match(p.text(), /The name is bad/);
	assert.ok(p.card(MAC.a), 'a name that was refused is still shown');
	p.end();
});

// ---- one switch ----

both(test, 'editing ports', async kind => {
	const p = await open(kind, answers(), { path: A });
	await p.pick(p.field('VLAN of port 2'), 30);
	await p.press('ACCESS', p.all('.upg-port')[4]);
	await p.press('TRUNK', p.all('.upg-port')[4]); // it is one already
	await p.press('More for port 3');
	const boxes = p.all('.upg-pop input');
	boxes[0].click();
	await settle();
	boxes[1].click();
	await settle();
	const f = await p.edit('Name of port 4');
	await p.type(f, 'Monitor');
	await p.leave(f);
	assert.deepEqual(p.sent('stage').map(x => x.edit), [{ port: 2, vlan: 30 }, { port: 5, mode: 'access' }, { port: 3, enabled: false }, { port: 3, isolated: false }, { port: 4, name: 'Monitor' }]);
	assert.ok(p.sent('stage').every(x => x.mac === MAC.a));

	// The management port.
	const one = p.all('.upg-port')[0];
	assert.match(p.text(one), /Uplink: locked/);
	assert.ok(p.all('.upg-modes button', one).every(b => b.disabled));
	assert.equal(p.button('More for port 1'), undefined);
	assert.ok(!p.named('Name of port 1').disabled);
	p.end();
});

both(test, 'the phone can do the same', async kind => {
	const p = await open(kind, answers(), { path: A, width: 390 });
	assert.equal(p.all('table').length, 0, 'there is a table on the phone');
	assert.match(p.text(p.all('.upg-row')[1]), /FOH.*ACCESS \u00b7 show \u00b7 VLAN 20.*\+2 more/);
	p.all('.upg-row-top')[1].click();
	await settle();
	const row = p.one('.upg-row-body');
	assert.match(p.text(row), /foh-laptop \u00b7 192\.0\.2\.21.*received 10\.0 GB/);
	await p.pick(p.field('VLAN of port 2'), 30);
	await p.press('TRUNK', row);
	p.all('input[type=checkbox]', row)[0].click();
	await settle();
	assert.deepEqual(p.sent('stage').map(x => x.edit), [{ port: 2, vlan: 30 }, { port: 2, mode: 'trunk' }, { port: 2, enabled: false }]);
	await p.press('More actions');
	await p.press('Reboot...');
	await p.press('Reboot', p.one('dialog'));
	assert.deepEqual(p.sent('reboot'), [{ mac: MAC.a }]);
	p.end();
});

both(test, 'an edit that is refused goes back', async kind => {
	const p = await open(kind, answers({ stage: { error: 'the router has no VLAN 30' } }), { path: A });
	const f = p.field('VLAN of port 2');
	await p.pick(f, 30);
	assert.equal(f.value, '20');
	assert.match(p.text(), /The router has no VLAN 30/);
	p.end();
});

both(test, 'applying, from staged to confirmed', async kind => {
	const p = await open(kind, answers({ switch: reply('switch-staged') }), { path: A });
	assert.match(p.text(p.one('.upg-bar')), /3 unsaved changes/);
	assert.equal(p.all('.upg-port.upg-changed').length, 3);
	await p.press('Show changes');
	assert.match(p.text(p.one('.upg-bar')), /from show \(VLAN 20\) to lighting \(VLAN 30\)/);
	assert.match(p.text(p.all('.upg-port')[4]), /Link to switch Flex-B/);

	// It could cut off Flex-B, so the daemon asks.
	p.answers.apply = a => a.confirm ? {} : reply('needs-confirm');
	await p.press('Apply');
	assert.match(p.text(p.one('dialog')), /Port 5 links to switch Flex-B.*factory reset/);
	await p.press('Cancel');
	assert.equal(p.sent('apply').length, 1);
	await p.press('Apply');
	p.answers.switch = reply('switch-sending');
	await p.press('Apply anyway');
	assert.deepEqual(p.sent('apply').map(a => a.confirm), [false, false, true]);
	assert.match(p.text(p.one('.upg-bar')), /Sending/);
	assert.equal(p.button('Apply'), undefined);
	assert.ok(p.named('Name of port 2').disabled);

	p.answers.switch = reply('switch');
	assert.equal(p.answers.switch.switch.change, 'applied');
	await p.refresh();
	assert.match(p.text(p.one('.upg-bar')), /Applied/);
	p.end();

	// Someone who opens the page later is not told about it again.
	const q = await open(kind, answers(), { path: A });
	assert.equal(q.all('.upg-bar').length, 0);
	q.end();
});

both(test, 'Apply does not overtake the edit just before it', async kind => {
	const p = await open(kind, answers({ switch: reply('switch-staged') }), { path: A });
	const slow = later();
	p.answers.stage = async () => { await slow.wait; return {}; };
	await p.pick(p.field('VLAN of port 2'), 20);
	await p.press('Apply');
	assert.equal(p.sent('apply').length, 0);
	slow.go();
	await settle();
	assert.deepEqual(p.calls.map(c => c[0]).filter(m => m === 'stage' || m === 'apply'), ['stage', 'apply']);
	p.end();
});

both(test, 'failed, offline and blocked', async kind => {
	let p = await open(kind, answers({ switch: reply('switch-failed') }), { path: A });
	assert.match(p.text(p.one('.upg-bar')), /Not confirmed/);
	await p.press('Retry');
	assert.equal(p.sent('apply').length, 1);
	p.end();

	const v = reply('switch-staged');
	v.switch.online = false;
	p = await open(kind, answers({ switch: v }), { path: A });
	assert.match(p.text(p.one('.upg-bar')), /Switch offline/);
	assert.equal(p.button('Apply'), undefined);
	await p.press('More actions');
	assert.ok(['Locate', 'LED', 'Reboot...', 'Factory reset...'].every(b => p.button(b).disabled));
	assert.ok(!p.button('Forget...').disabled, 'one that is offline cannot be forgotten');
	await p.press('Discard');
	assert.deepEqual(p.sent('discard'), [{ mac: MAC.a }]);
	p.end();

	p = await open(kind, answers({ switch: reply('switch-blocked') }), { path: A });
	assert.match(p.text(), /Set VLAN 1 as untagged\. Port config locked/);
	assert.ok(p.field('VLAN of port 2').disabled && p.field('Copy from').disabled);
	await p.press('More actions');
	assert.ok(['Locate', 'LED', 'Reboot...'].every(b => !p.button(b).disabled) && !p.named('Name of port 2').disabled);
	p.end();
});

both(test, 'typing a VLAN number when the router\'s are not known', async kind => {
	const p = await open(kind, answers({ switch: reply('switch-unknown') }), { path: A });
	const f = p.field('VLAN of port 2');
	assert.equal(f.tagName, 'INPUT');
	await p.type(f, '5000');
	await p.leave(f);
	assert.match(p.text(), /must be 1 to 4094/);
	assert.equal(f.value, '20');
	await p.type(f, '40');
	await p.key(f, 'Enter');
	assert.deepEqual(p.sent('stage').map(x => x.edit), [{ port: 2, vlan: 40, manual: true }]);
	p.end();
});

both(test, 'a VLAN that is not on the router', async kind => {
	for (const width of [1200, 390]) {
		const s = reply('switch');
		Object.assign(s.config.ports[1], { mode: 'access', vlan: 20 });
		const p = await open(kind, answers({ switch: s }), { path: A, width });
		if (width === 390) {
			p.all('.upg-row-top')[1].click();
			await settle();
		}
		const field = () => p.field('VLAN of port 2');
		await p.pick(field(), 'other');
		assert.equal(field().tagName, 'INPUT');
		assert.equal(p.document.activeElement === field() || p.window.document.activeElement.shadowRoot?.activeElement === field(), true, 'it has to be clicked first');
		await p.refresh();
		assert.equal(field().tagName, 'INPUT', 'the timer closed it');
		await p.key(field(), 'Escape');
		assert.equal(field().tagName, 'SELECT');
		assert.equal(field().value, '20');
		assert.equal(p.sent('stage').length, 0);

		await p.pick(field(), 'other');
		await p.type(field(), '40');
		await p.key(field(), 'Enter');
		assert.deepEqual(p.sent('stage').map(x => x.edit), [{ port: 2, vlan: 40, manual: true }]);

		Object.assign(s.config.ports[1], { vlan: 40, manual: true });
		await p.refresh();
		assert.equal(field().value, '40');
		assert.match(p.text(), /VLAN 40 \(manual\)/);
		assert.match(p.text(), /VLANnot on router/);
		assert.equal(p.all('.upg-label .upg-amber').length, 0, 'a VLAN that was meant is shown as a warning');
		s.config.ports[1].manual = false;
		await p.refresh();
		assert.match(p.one('.upg-label .upg-amber').textContent, /no longer on router/);
		await p.pick(field(), 20);
		assert.deepEqual(p.sent('stage')[1].edit, { port: 2, vlan: 20 });
		p.end();
	}
});

both(test, 'nothing can be changed while a switch is being adopted', async kind => {
	const s = reply('switch');
	s.switch.state = 'provisioning';
	const a = answers({ switch: s });
	const p = await open(kind, a, { path: A });
	assert.match(p.text(), /Provisioning: config locked/);
	assert.equal(p.all('.upg-locked').length, 2, 'the header and the ports do not look locked');
	for (const name of ['Name of port 2', 'Copy from'])
		assert.ok(p.all('[aria-label="' + name + '"]').every(x => x.disabled), name);
	await p.press('More actions');
	for (const name of ['ACCESS', 'TRUNK', 'Reboot...', 'Factory reset...', 'Forget...', 'LED', 'Locate']) {
		const b = p.all('button').filter(x => x.textContent.trim() === name);
		assert.ok(b.length && b.every(x => x.disabled), name);
	}
	s.switch.state = 'in sync';
	await p.refresh();
	assert.doesNotMatch(p.text(), /Provisioning: config locked/);
	assert.equal(p.all('.upg-locked').length, 0);
	assert.ok(!p.button('Reboot...').disabled);
	p.end();
});

both(test, 'mirroring', async kind => {
	const p = await open(kind, answers(), { path: A });
	await p.pick(p.field('Copy from'), 2);
	assert.equal(p.sent('stage').length, 0, 'half a mirror was sent');
	await p.refresh();
	assert.equal(p.field('Copy from').value, '2');
	const to = [...p.field('Copy to').options].map(o => o.value);
	assert.deepEqual(to, ['0', '3', '4', '5'], 'the management port or the source is offered');
	await p.pick(p.field('Copy to'), 4);
	assert.deepEqual(p.sent('stage').map(x => x.edit), [{ mirror: { source: 2, dest: 4 } }]);
	p.end();

	for (const width of [1200, 390]) {
		const r = await open(kind, answers({ switch: reply('switch-long') }), { path: A, width });
		const ports = r.all('.upg-port, .upg-row').map(x => x.textContent);
		assert.match(ports[1], /Copied to port 5/);
		assert.match(ports[4], /Copy of port 2/);
		assert.equal(ports.filter(x => /Cop(y of|ied to) port/.test(x)).length, 2);
		assert.equal(r.all('.upg-copy .upg-tag-on').length, 2);
		r.end();
	}

	const q = await open(kind, answers({ switch: reply('switch-long') }), { path: A });
	await q.pick(q.field('Copy from'), 0);
	assert.deepEqual(q.sent('stage').map(x => x.edit), [{ mirror: { source: 0, dest: 0 } }]);
	q.end();
});

both(test, 'LED, Locate and Reboot show that they are busy', async kind => {
	const p = await open(kind, answers(), { path: A });
	const wait = later();
	p.answers.led = async () => { await wait.wait; return {}; };
	await p.press('LED');
	assert.ok(p.button('LED: sending...').disabled);
	p.answers.switch.switch.led_pending = true;
	wait.go();
	await settle();
	assert.ok(p.button('LED: sending...').disabled, 'it stopped before the switch had it');
	assert.deepEqual(p.sent('led'), [{ mac: MAC.a, on: false }]);
	Object.assign(p.answers.switch.switch, { led_pending: false, led: false, rebooting: true, locate_pending: true });
	await p.refresh();
	await p.press('More actions');
	assert.ok(p.button('LED').getAttribute('aria-checked') === 'false' && p.button('Restarting...').disabled && p.button('Starting...').disabled);
	p.end();
});

both(test, 'a command that worked shows no error', async kind => {
	const p = await open(kind, answers(), { path: A });
	const none = () => assert.ok(!/not responding/.test(p.text()), p.text());
	await p.press('Locate');
	none();
	await p.press('LED');
	none();
	await p.pick(p.field('VLAN of port 2'), 30);
	none();
	p.end();
});

both(test, 'edits lost in a restart', async kind => {
	const p = await open(kind, answers({ switch: reply('switch-staged') }), { path: A });
	p.answers.switch = { ...reply('switch'), run: 'another' };
	await p.refresh();
	assert.match(p.text(), /restarted\. Unsaved changes were lost/);
	await p.press('Close');
	await p.refresh();
	assert.ok(!/were lost/.test(p.text()));
	p.end();
});

// ---- Snapshots, Settings, clock, version ----

both(test, 'snapshots', async kind => {
	const p = await open(kind, answers(), { path: 'snapshots' });
	assert.match(p.text(p.all('tbody tr')[0]), /^3about .*clock not set.*Before apply.*Port 3: isolated/);
	assert.equal(p.all('button').filter(b => b.textContent === 'Delete...').length, 1, 'only one taken by hand can be deleted');
	await p.press('Take snapshot...');
	assert.ok(p.button('Take snapshot', p.one('dialog')).disabled);
	await p.type(p.one('dialog input'), 'Get-out');
	await p.press('Take snapshot', p.one('dialog'));
	assert.deepEqual(p.sent('snapshot_save'), [{ mac: MAC.a, name: 'Get-out' }]);
	await p.press('Delete...');
	await p.press('Delete', p.one('dialog'));
	assert.deepEqual(p.sent('snapshot_delete'), [{ mac: MAC.a, seq: 2 }]);
	p.answers.switch = reply('switch-staged');
	await p.press('Restore...', p.all('tbody tr')[2]);
	await p.press('Stage');
	assert.deepEqual(p.sent('restore'), [{ mac: MAC.a, seq: 1 }]);
	assert.equal(p.sent('apply').length, 0);
	assert.match(p.text(), /Snapshot 1 staged.*3 unsaved changes/, 'it did not go to the switch');
	p.answers.switch = reply('switch');
	await p.refresh();
	assert.match(p.text(), /Snapshot 1 staged/, 'a later discard changed what was said');
	p.end();

	const q = await open(kind, answers({ switch: reply('switch') }), { path: 'snapshots/' + MAC.a });
	await q.press('Restore...', q.all('tbody tr')[2]);
	await q.press('Stage');
	assert.match(q.text(), /Snapshot 1 matches current config/);
	q.end();
});

both(test, 'settings', async kind => {
	const p = await open(kind, answers(), { path: 'settings' });
	assert.match(p.text(), /http:\/\/unifi:8080\/inform/);
	assert.match(p.text(), /Not set since boot/);
	const log = [...p.all('a')].find(a => a.textContent === 'View log');
	assert.equal(log.getAttribute('href'), kind === 'gl' ? '#/logview' : '/cgi-bin/luci/admin/status/logs');
	await p.pick(p.field('Log level'), 'debug');
	assert.deepEqual(p.sent('set_log_level'), [{ level: 'debug' }]);
	p.end();
});

both(test, 'the clock banner', async kind => {
	const p = await open(kind, answers());
	assert.match(p.text(), /clock not set/);
	await p.press('Set from this device');
	const [{ time }] = p.sent('set_clock');
	assert.ok(Math.abs(time - Date.now() / 1000) < 5, 'the clock is sent in seconds');
	await p.press('Not now');
	await p.refresh();
	assert.ok(!/clock not set/.test(p.text()));
	p.end();

	const s = reply('status');
	s.clock = { state: 'ntp', time: 1 };
	const q = await open(kind, answers({ status: s }));
	assert.ok(!/clock not set/.test(q.text()));
	q.end();
});

both(test, 'a page from another version asks for a reload', async kind => {
	const p = await open(kind, answers());
	assert.equal(p.button('Reload'), undefined);
	p.answers.status.version = '9.9.9-1';
	await p.refresh();
	assert.ok(p.button('Reload'));
	assert.match(p.text(), /Package updated/);
	assert.ok(!/reinstall/.test(p.text()));
	p.end();

	// Fresh, and still not the same: only then is it about the packages.
	const q = await open(kind, answers({ status: { ...reply('status'), version: '9.9.9-1' } }));
	assert.match(q.text(), /reinstall both packages/);
	q.end();
});

// ---- the wrappers ----

both(test, 'closing the page stops it', async kind => {
	if (kind === 'luci')
		return; // LuCI loads a new document for each page
	const p = await open(kind, answers());
	p.close();
	const n = p.calls.length;
	await p.refresh();
	await new Promise(done => setTimeout(done, 3300)); // longer than the page waits between two questions
	assert.equal(p.calls.length, n);
	assert.equal(p.all('.upg, style').length, 0);
	p.end();
});

test('Back and reload work in LuCI', async () => {
	const p = await open('luci', answers(), { path: A });
	assert.match(p.text(), /Connected devices/);
	p.window.location.hash = '';
	await settle();
	await settle();
	assert.match(p.text(), /Waiting for adoption/);
	p.end();
});

test('VLAN links go to the right place', async () => {
	const s = answers();
	let p = await open('gl', s, { path: A });
	assert.equal(p.one('a').getAttribute('href'), '#/vlan');
	p.end();
	p = await open('luci', s, { path: A });
	assert.equal(p.all('a').length, 0, 'GL firmware must not send people to LuCI\'s Interfaces page');
	p.end();
	s.switch.gl = false;
	p = await open('luci', s, { path: A });
	assert.match(p.one('a').getAttribute('href'), /admin\/network\/network$/);
	p.end();
});

test('nothing comes from the internet, and nothing is added as HTML', () => {
	for (const f of [files.luci, files.gl]) {
		assert.ok(!/https?:\/\//.test(f.replaceAll("xmlns='http://www.w3.org/2000/svg'", '')));
		assert.ok(!/innerHTML|outerHTML|insertAdjacentHTML|document\.write/.test(f));
		assert.ok(!/@[A-Z]+@/.test(f), 'a name was not filled in');
	}
	assert.match(files.luciFile, /^page-[0-9-]+\.js$/, 'a dot in the name would confuse LuCI');
});

both(test, 'a switch cut off by a change can be brought back', async kind => {
	for (const width of [1200, 390])
		for (const path of ['', A]) {
			const p = await open(kind, answers({ status: reply('status-lost'), switch: reply('switch-lost') }), { path, width });
			assert.match(p.text(), /Switch Flex-B offline since change to switch Flex-A port 5/);
			await p.press('Revert');
			assert.deepEqual(p.sent('revert').map(x => x.mac), [MAC.a]);
			p.end();
		}
});

both(test, 'no other VLANs is said where VLANs are, and not as a banner', async kind => {
	const problems = [{ code: 'none-tagged', text: 'no other VLANs on router uplink port, all switch ports on same network' }];
	const status = reply('status'), v = reply('switch'), s = reply('settings');
	status.problems = v.vlans.problems = s.vlans.problems = problems;
	for (const [path, want] of [['', 0], [A, 1], ['settings', 1]]) {
		const p = await open(kind, answers({ status, switch: v, settings: s }), { path });
		assert.equal((p.text().match(/no other VLANs|Add VLANs: .*LAN/gi) || []).length, want, path);
		assert.ok(![...p.all('.upg-note')].some(x => /VLANs/.test(x.textContent)), path);
		p.end();
	}
});

both(test, 'a router with an RTC keeps its time', async kind => {
	for (const rtc of [false, true]) {
		const s = reply('settings');
		s.clock.rtc = rtc;
		const p = await open(kind, answers({ settings: s }), { path: 'settings' });
		assert.equal(/no RTC/.test(p.text()), !rtc);
		p.end();
	}
});

both(test, 'names can have any character in them', async kind => {
	const name = "Matt's désk (left), A+B";
	const p = await open(kind, answers(), { path: A });
	await p.press('Name of port 2: ' + reply('switch').config.ports[1].name);
	await p.type(p.field('Name of port 2'), name);
	await p.key(p.field('Name of port 2'), 'Enter');
	assert.deepEqual(p.sent('stage').map(x => x.edit.name), [name]);
	assert.doesNotMatch(p.text(), /Invalid params/);
	p.end();
});

both(test, 'a new switch on the wrong VLAN', async kind => {
	const p = await open(kind, answers({ status: reply('status-misplaced') }));
	const notes = p.all('.upg-note').map(x => x.textContent).filter(x => /Possible new switch/.test(x));
	assert.equal(notes.length, 2);
	assert.match(notes[0], /VLAN 20, switch Flex-A port 2\. Move to trunk port/);
	assert.match(notes[1], /VLAN 30.*00:00:5e:00:53:15/);
	await p.press('Open switch Flex-A');
	assert.match(p.text(), /Port mirroring/);
	p.end();
});

both(test, 'factory reset', async kind => {
	for (const width of [1200, 390]) {
		const p = await open(kind, answers({ factory_reset: { ok: true } }), { path: A, width });
		await p.press('More actions');
		await p.press('Factory reset...');
		assert.match(p.text(p.one('dialog')), /Factory reset switch Flex-A\?.*restored on re-adoption/);
		assert.equal(p.sent('factory_reset').length, 0);
		await p.press('Factory reset', p.one('dialog'));
		assert.deepEqual(p.sent('factory_reset'), [{ mac: MAC.a }]);
		assert.ok(p.card(MAC.b), 'it goes back to the list');
		p.end();
	}
	const s = reply('switch');
	s.switch.resetting = true;
	const p = await open(kind, answers({ switch: s }), { path: A });
	assert.match(p.text(), /Factory reset in progress.*Resetting/);
	await p.press('More actions');
	assert.ok(p.button('Reboot...').disabled);
	p.end();
});

both(test, 'forget a switch from its page', async kind => {
	const p = await open(kind, answers({ forget: { ok: true } }), { path: A });
	await p.press('More actions');
	await p.press('Forget...');
	assert.match(p.text(p.one('dialog')), /Forget switch Flex-A\?.*Factory resets switch, and deletes saved config/);
	await p.press('Forget', p.one('dialog'));
	assert.deepEqual(p.sent('forget'), [{ mac: MAC.a, force: false }]);
	assert.ok(p.card(MAC.b), 'it goes back to the list');
	p.end();
});

both(test, 'switches in settings', async kind => {
	const s = reply('settings');
	const p = await open(kind, answers({ settings: s, reset_all: { ok: true }, forget_all: { ok: true }, forget: { ok: true }, factory_reset: { ok: true } }), { path: 'settings' });
	for (const [text, yes, method, says] of [['Reset all...', 'Reset all', 'reset_all', /Saved config kept/], ['Forget all...', 'Forget all', 'forget_all', /Deletes saved config/]]) {
		await p.press('More for all switches');
		await p.press(text);
		assert.ok(!p.button('Reset all...'), 'the menu has closed');
		assert.match(p.text(p.one('dialog')), /Factory resets 2 online switches/);
		assert.match(p.text(p.one('dialog')), says);
		assert.match(p.text(p.one('dialog')), /Offline, skipped: USW-Flex-Mini 5312/);
		await p.press(yes, p.one('dialog'));
		assert.equal(p.sent(method).length, 1);
	}
	await p.press('More for switch USW-Flex-Mini 5312');
	assert.ok(p.button('Factory reset switch USW-Flex-Mini 5312').disabled, 'it is offline');
	await p.press('Forget switch USW-Flex-Mini 5312');
	assert.match(p.text(p.one('dialog')), /Switch offline/);
	await p.press('Forget', p.one('dialog'));
	assert.deepEqual(p.sent('forget'), [{ mac: MAC.c, force: true }]);
	await p.press('More for all switches');
	assert.ok(p.button('Reset all...'), 'it stays in settings');

	s.saved.forgetting = true;
	s.saved.list = [{ mac: MAC.a, name: 'Flex-A', state: 'none', result: 'done' }, { mac: MAC.b, name: 'Flex-B', state: 'online', result: 'waiting' }, { mac: MAC.c, name: 'x', state: 'offline', result: 'failed' }];
	await p.refresh();
	assert.match(p.text(), /Flex-A.*Forgotten.*Flex-B.*Resetting.*x.*not confirmed/);
	assert.ok(p.button('Reset all...').disabled && p.button('Forget all...').disabled);
	s.saved.list = [{ mac: MAC.a, name: 'Flex-A', state: 'saved' }, { mac: MAC.b, name: 'Flex-B', state: 'resetting' }, { mac: MAC.c, name: 'x', state: 'offline' }];
	await p.refresh();
	assert.deepEqual(p.all('.upg-pill').slice(0, 3).map(x => x.textContent), ['Config saved', 'Resetting...', 'Offline']);
	assert.ok(p.button('Reset all...').disabled && !p.button('Forget all...').disabled);
	await p.press('More for switch Flex-B');
	assert.ok(p.button('Forget switch Flex-B').disabled);
	await p.press('More for switch x');
	assert.ok(!p.button('Forget switch x').disabled);

	s.saved.list = [{ mac: MAC.a, name: 'Flex-A', state: 'online' }];
	await p.refresh();
	await p.press('More for switch Flex-A');
	await p.press('Factory reset switch Flex-A');
	await p.press('Factory reset', p.one('dialog'));
	assert.deepEqual(p.sent('factory_reset'), [{ mac: MAC.a }]);
	assert.match(p.text(), /Cached firmware/, 'it stays in settings');
	p.end();
});

// ---- firmware ----

both(test, 'firmware in Settings', async kind => {
	const p = await open(kind, answers(), { path: 'settings' });
	assert.match(p.text(), /Cached firmware.*2\.9\.0\.950.*On router/);
	assert.ok(!p.text().includes('1.6.3.574'), 'old ones are folded away');
	await p.press('Show older versions');
	assert.ok(p.text().includes('1.6.3.574'));
	assert.ok(p.text().includes('Hide older versions'));
	await p.press('Download firmware 2.1.3.755');
	assert.deepEqual(p.sent('firmware_get'), [{ model: 'USMINI', version: '2.1.3.755' }]);
	await p.press('Check for new versions');
	assert.equal(p.sent('firmware_check').length, 1);
	await p.press('Delete firmware 2.9.0.950');
	assert.equal(p.sent('firmware_delete').length, 0, 'it asks first');
	await p.press('Delete', p.one('dialog'));
	assert.deepEqual(p.sent('firmware_delete'), [{ model: 'USMINI', version: '2.9.0.950' }]);

	p.answers.firmware.checking = true;
	p.answers.firmware.failed = 'no answer from Ubiquiti server';
	await p.refresh();
	assert.ok(p.button('Checking...').disabled && p.button('Download firmware 2.1.3.755').disabled);
	p.answers.firmware.checking = false;
	await p.refresh();
	const card = () => p.text([...p.all('.upg-card')].find(x => /^Cached firmware/.test(p.text(x))));
	assert.match(card(), /No answer from Ubiquiti server/);
	await p.press('Close');
	await p.refresh();
	assert.ok(!/No answer/.test(p.text()), 'it is said once');
	await p.press('Check for new versions'); // fails before the page can see it under way
	assert.match(card(), /No answer from Ubiquiti server/);
	p.end();

	const later = await open(kind, p.answers, { path: 'settings' });
	assert.ok(!/No answer/.test(later.text()), 'not after a reload');
	later.end();
});

both(test, 'updating from the Switches card', async kind => {
	const s = reply('settings'), sw = (mac, name, more) => ({ mac, name, state: 'online', model: 'USMINI', firmware: '2.1.3.755', ...more });
	const ready = { update: '2.9.0.950', update_ready: true, update_untested: true };
	s.saved.list = [sw(MAC.a, 'Flex-A', ready), sw(MAC.b, 'Flex-B', { firmware: '2.9.0.950' }), sw(MAC.c, 'Flex-C', { ...ready, state: 'offline' })];
	const p = await open(kind, answers({ settings: s, upgrade: { ok: true }, upgrade_all: { ok: true }, firmware_get: { ok: true } }), { path: 'settings' });
	assert.ok(!p.button('Update switch Flex-B') && !p.button('Update switch Flex-C'), 'only where there is something to do');
	await p.press('Update switch Flex-A');
	assert.match(p.text(p.one('dialog')), /switch Flex-A.*Current2\.1\.3\.755New2\.9\.0\.950.*not tested with this controller.*drops all ports/);
	await p.press('Update', p.one('dialog'));
	assert.deepEqual(p.sent('upgrade'), [{ mac: MAC.a, version: '2.9.0.950' }]);
	await p.press('Update all...');
	assert.match(p.text(p.one('dialog')), /Updates 1 switch, one at a time, furthest from router first.*Firmware 2\.9\.0\.950 not tested.*Offline, skipped: Flex-C/);
	await p.press('Update all', p.one('dialog'));
	assert.equal(p.sent('upgrade_all').length, 1);

	s.saved.list[0].updating = 'updating';
	Object.assign(s.saved.list[1], ready, { updating: 'queued' });
	await p.refresh();
	assert.match(p.text(), /Flex-A.*Updating\.\.\..*Flex-B.*Update queued/);
	await p.press('More for all switches');
	assert.ok(p.button('Reset all...').disabled && !p.button('Update switch Flex-A'));
	await p.press('More for switch Flex-A');
	assert.ok(p.button('Forget switch Flex-A').disabled && p.button('Factory reset switch Flex-A').disabled);

	Object.assign(s.saved.list[0], { updating: 'failed', update_error: 'switch did not fetch the file' });
	s.saved.list[1] = sw(MAC.b, 'Flex-B', { firmware: '2.9.0.950' });
	await p.refresh();
	assert.match(p.text(), /Flex-A.*Switch did not fetch the file.*Update failed/);

	s.saved.list = [sw(MAC.a, 'Flex-A', { update: '2.1.6.762' })];
	await p.refresh();
	await p.press('Update all...');
	assert.match(p.text(p.one('dialog')), /2\.1\.6\.762 not on router/);
	await p.press('Download', p.one('dialog'));
	assert.deepEqual(p.sent('firmware_get'), [{ model: 'USMINI', version: '2.1.6.762' }]);
	assert.equal(p.sent('upgrade_all').length, 1);

	s.saved.list = [sw(MAC.b, 'Flex-B', {})];
	await p.refresh();
	assert.ok(!/Update all/.test(p.text()), 'nothing to update');
	p.end();
});

both(test, 'a firmware file is sent in parts', async kind => {
	const p = await open(kind, answers({ firmware_upload: a => a.last ? { ok: true, version: '2.1.6.762' } : { ok: true } }), { path: 'settings' });
	p.answers.firmware.models[0].upload_size = 60000;
	await p.refresh();
	const bytes = Buffer.alloc(200000, 0).map((_, i) => i * 7 % 256); // every byte there is
	const f = p.one('input[type=file]');
	Object.defineProperty(f, 'files', { value: [new p.window.File([bytes], 'fw.bin')] });
	f.dispatchEvent(new p.window.Event('change', { bubbles: true }));
	for (let i = 0; i < 100 && !p.text().includes('on router \u00d7') && !/✓/.test(p.text()); i++)
		await settle();
	const parts = p.sent('firmware_upload');
	assert.deepEqual(parts.map(x => [x.model, x.offset, x.last]), [['USMINI', 0, false], ['USMINI', 24576, false], ['USMINI', 49152, true]]);
	assert.ok(Buffer.concat(parts.map(x => Buffer.from(x.data, 'base64url'))).equals(bytes.subarray(0, 60000)), 'only as much as an image can be');
	assert.match(p.text(), /✓ Firmware 2\.1\.6\.762 on router/);

	p.answers.firmware_upload = { error: 'not a firmware file for this model, or damaged' };
	f.dispatchEvent(new p.window.Event('change', { bubbles: true }));
	for (let i = 0; i < 100 && !/Not a firmware/.test(p.text()); i++)
		await settle();
	assert.match(p.text(), /Not a firmware file/);
	assert.ok(!p.one('input[type=file]').disabled);
	p.end();
});

both(test, 'a version from a file has no date', async kind => {
	const p = await open(kind, answers(), { path: 'settings' }), list = p.answers.firmware.models[0].releases;
	list.unshift({ version: '3.0.0.1', released: '', size: 1, kept: true, untested: true });
	await p.refresh();
	assert.match(p.text(), /3\.0\.0\.1USW-Flex-Mini \u00b7 not tested/);
	assert.ok(!/2\.1\.6\.762USW-Flex-Mini \u00b7 released [-\d]+ \u00b7 not tested/.test(p.text()), 'one that was tried');
	p.end();
});

both(test, 'installing firmware', async kind => {
	const p = await open(kind, answers(), { path: A });
	await p.press('More actions');
	await p.press('Firmware...');
	assert.match(p.text(p.one('dialog')), /Current2\.1\.6\.762.*2\.9\.0\.950 \(not tested\).*2\.9\.0\.950 not tested with this controller.*all ports drop/);
	await p.press('Install');
	assert.deepEqual(p.sent('upgrade'), [{ mac: MAC.a, version: '2.9.0.950' }]);

	p.answers.switch = reply('switch-upgrading');
	await p.refresh();
	assert.match(p.text(), /Installing firmware 2\.9\.0\.950: waiting for switch to fetch file\. Do not power off\..*Updating\.\.\./);
	assert.ok(p.button('LED').disabled && p.button('TRUNK', p.all('.upg-port')[1]).disabled);
	p.answers.switch.switch.online = false; // while it restarts
	await p.refresh();
	assert.match(p.text(), /Updating\.\.\./);

	p.answers.switch = reply('switch-upgrading');
	Object.assign(p.answers.switch.switch, { firmware: '2.9.0.950' }).upgrade.step = 'done';
	await p.refresh();
	assert.match(p.text(), /Switches › Flex-A✓ Switch Flex-A on firmware 2\.9\.0\.950/, 'below the breadcrumb');
	await p.press('Close');
	await p.refresh();
	assert.ok(!/✓ Switch/.test(p.text()), 'it is said once');

	p.answers.switch = reply('switch-upgrade-failed');
	await p.refresh();
	assert.match(p.text(), /Firmware 2\.9\.0\.950 not installed: switch did not fetch the file/);
	assert.ok(!p.button('TRUNK', p.all('.upg-port')[1]).disabled);
	p.end();
});

both(test, 'no firmware to install', async kind => {
	const p = await open(kind, answers(), { path: A });
	p.answers.switch.firmware = [];
	await p.refresh();
	await p.press('More actions');
	await p.press('Firmware...');
	await p.press('Open Settings');
	assert.match(p.text(), /Router clock/);
	assert.equal(p.sent('upgrade').length, 0);
	p.end();
});

// ---- found in the review of 31 Dec 2026 ----

both(test, 'a reply the page cannot draw does not stop it for good', async kind => {
	const p = await open(kind, answers());
	const good = p.answers.status;
	p.answers.status = { ...good, switches: [{ mac: A }], networks: 7, misplaced: undefined };
	await p.refresh().catch(() => {});
	p.answers.status = JSON.parse(JSON.stringify(good));
	p.answers.status.switches[0].name = 'Back again';
	await p.refresh();
	assert.match(p.text(), /Back again/);
	p.errors.length = 0; // the bad reply may well be in the browser's console
	p.end();
});

test('Back leaves the Snapshots page in LuCI', async () => {
	for (const typed of [false, true]) {
		const p = await open('luci', answers());
		const before = p.window.history.length;
		if (typed)
			p.window.location.hash = 'snapshots';
		else
			await p.press('Snapshots');
		for (let i = 0; i < 5; i++)
			await settle();
		assert.match(p.window.location.hash, /^#snapshots\/./);
		assert.equal(p.window.history.length, before + 1);
		p.end();
	}
});

test('an address that makes no sense shows the Switches page in LuCI', async () => {
	const p = await open('luci', answers(), { path: '%' });
	assert.match(p.text(), /Waiting for adoption/);
	p.end();
});

both(test, 'what is under way on one switch does not show on the next', async kind => {
	const slow = later();
	const staged = args => {
		const r = reply('switch-staged');
		r.switch.mac = args.mac;
		return r;
	};
	const p = await open(kind, answers({ switch: staged, apply: () => slow.wait }), { path: A });
	await p.press('Apply');
	assert.match(p.text(p.one('.upg-bar')), /Sending/);
	await p.press('Switches');
	await p.press('Open', p.card(MAC.b));
	assert.match(p.text(p.one('.upg-bar')), /3 unsaved changes/);
	assert.ok(!p.button('Apply').disabled);
	slow.go({});
	await settle();
	p.end();
});

both(test, 'forgetting a switch does not take away the page opened since', async kind => {
	const slow = later();
	const p = await open(kind, answers({ forget: () => slow.wait }), { path: A });
	await p.press('More actions');
	await p.press('Forget...');
	await p.press('Forget', p.one('dialog'));
	await p.press('Switches');
	await p.press('Settings');
	slow.go({});
	await settle();
	await settle();
	assert.match(p.text(), /Cached firmware/);
	p.end();
});

both(test, 'the focus goes back to the button that opened a menu or dialog', async kind => {
	const p = await open(kind, answers(), { path: A });
	const more = p.button('More actions');
	more.focus();
	await p.press('More actions');
	p.button('Reboot...').focus();
	await p.key(p.document.activeElement, 'Escape');
	assert.equal(p.document.activeElement, more);
	await p.press('More actions');
	p.button('Reboot...').focus();
	await p.press('Reboot...');
	p.button('Cancel').focus();
	await p.press('Cancel');
	assert.equal(p.document.activeElement, more);
	p.end();
});

both(test, 'an object in place of a text is not made into an element', async kind => {
	const s = reply('status');
	s.switches[0].name = { tag: 'iframe', attrs: { srcdoc: 'x' }, kids: [] };
	const p = await open(kind, answers({ status: s }));
	assert.equal(p.all('iframe').length, 0);
	p.end();
});

test('the page asks again by itself', async () => {
	const p = await open('gl', answers());
	const n = p.calls.length;
	await new Promise(done => setTimeout(done, 3300));
	assert.ok(p.calls.length > n);
	p.end();
});

both(test, 'a tick stays while it is being sent', async kind => {
	const slow = later();
	const p = await open(kind, answers({ stage: () => slow.wait }), { path: A });
	await p.press('More for port 2');
	const box = p.all('.upg-pop input')[0], was = box.checked;
	box.click();
	await settle();
	assert.equal(p.all('.upg-pop input')[0].checked, !was);
	slow.go({});
	await settle();
	p.end();
});

both(test, 'the dialog for all switches follows what is online', async kind => {
	const s = reply('settings');
	const p = await open(kind, answers({ settings: s }), { path: 'settings' });
	await p.press('More for all switches');
	await p.press('Forget all...');
	assert.match(p.text(p.one('dialog')), /Offline, skipped/);
	p.answers.settings = JSON.parse(JSON.stringify(s));
	p.answers.settings.saved.list.forEach(x => { if (x.state === 'offline') x.state = 'online'; });
	await p.refresh();
	assert.ok(!/Offline, skipped/.test(p.text(p.one('dialog'))));
	p.end();
});
