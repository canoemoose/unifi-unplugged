// A very small way to draw: the views return a description of the page, and
// patch() changes only what is different. So a refresh never replaces a field
// someone is typing in, or a menu that is open.
//
// Text is only ever added as text. There is no way to add HTML.

// h describes an element. attrs can hold key (which one it is, in a list),
// onclick and the like, and onmount, which runs once when it is on the page.
var OURS = {}; // on what h made, so that nothing in a reply can pass for it

function h(tag, attrs) {
	return { ours: OURS, tag: tag, attrs: attrs || {}, kids: Array.prototype.slice.call(arguments, 2) };
}

// flatten gives each child a key: its own, or its place. A child that is left
// out (null, false) still counts as a place, so the others keep theirs.
function flatten(kids, prefix, out) {
	kids.forEach(function (k, i) {
		if (k === null || k === undefined || k === false || k === true || k === '')
			return;
		if (Array.isArray(k)) {
			flatten(k, prefix + i + '/', out);
			return;
		}
		var v = k.ours === OURS ? k : { text: String(k) };
		out.push({ v: v, key: prefix + (v.attrs && v.attrs.key !== undefined ? 'k' + v.attrs.key : i) });
	});
	return out;
}

function patch(el, kids) {
	var later = [];
	patchKids(el, kids, later);
	later.forEach(function (f) { f(); });
}

function patchKids(el, kids, later) {
	var want = flatten(kids, '', []), old = {};
	Array.from(el.childNodes).forEach(function (n) {
		if (n._key === undefined)
			return;
		if (old[n._key])
			n.remove();
		else
			old[n._key] = n;
	});
	var nodes = want.map(function (w) {
		var n = old[w.key], tag = w.v.tag;
		if (n && (n._tag || '') === (tag || ''))
			delete old[w.key];
		else {
			n = tag ? el.ownerDocument.createElement(tag) : el.ownerDocument.createTextNode('');
			n._key = w.key;
			n._tag = tag;
			if (tag && w.v.attrs.onmount)
				later.push(function () { w.v.attrs.onmount(n); });
		}
		return n;
	});
	// The old ones go first, so that nothing that stays has to move: a field
	// that is moved loses its focus.
	Object.keys(old).forEach(function (k) { old[k].remove(); });
	var at = el.firstChild;
	nodes.forEach(function (n, i) {
		if (n === at)
			at = at.nextSibling;
		else
			el.insertBefore(n, at);
		if (n._tag)
			patchElement(n, want[i].v, later);
		else if (n.data !== want[i].v.text)
			n.data = want[i].v.text;
	});
}

function patchElement(el, v, later) {
	// Changing the choices of a menu that is open would close it.
	if (el._open)
		return;
	var was = el._attrs || {}, now = v.attrs;
	Object.keys(was).forEach(function (k) {
		if (!(k in now))
			setAttr(el, k, null);
	});
	patchKids(el, v.kids, later);
	Object.keys(now).forEach(function (k) {
		setAttr(el, k, now[k]);
	});
	el._attrs = now;
}

function setAttr(el, k, x) {
	if (k === 'key' || k === 'onmount')
		return;
	if (k.slice(0, 2) === 'on') {
		el._on = el._on || {};
		if (!(k in el._on))
			el.addEventListener(k.slice(2), function (ev) {
				if (el._on[k])
					el._on[k](ev);
			});
		el._on[k] = x;
		return;
	}
	if (k === 'value') {
		// The text someone is typing is theirs until they leave the field.
		if (el === el.ownerDocument.activeElement && el._tag === 'input')
			return;
		x = x === null || x === undefined ? '' : String(x);
		if (el.value !== x)
			el.value = x;
		return;
	}
	// Nor is the field taken from under them: some browsers drop the text then.
	if (k === 'disabled' && x && el === el.ownerDocument.activeElement && el.type === 'text')
		return;
	if (k === 'checked') {
		if (el.checked !== !!x)
			el.checked = !!x;
		return;
	}
	if (x === null || x === undefined || x === false)
		el.removeAttribute(k);
	else {
		x = x === true ? '' : String(x);
		if (el.getAttribute(k) !== x)
			el.setAttribute(k, x);
	}
}

// ---- parts used all over ----

function button(text, onclick, o) {
	o = o || {};
	return h('button', {
		type: 'button', class: 'upg-btn' + (o.kind ? ' upg-' + o.kind : ''), disabled: !!o.disabled,
		title: o.title, 'aria-expanded': o.expanded, 'aria-label': o.label, 'aria-pressed': o.pressed, onclick: onclick
	}, text);
}

// textField saves on Enter or when it is left, and puts the old text back on
// Escape.
function textField(o) {
	return h('input', {
		type: 'text', class: 'upg-in ' + (o.class || ''), value: o.value, maxlength: o.max || 32, placeholder: o.placeholder,
		'aria-label': o.label, disabled: !!o.disabled, inputmode: o.inputmode, autocomplete: 'off', spellcheck: 'false',
		onmount: o.onmount,
		onfocus: function (ev) { ev.target._was = ev.target.value; },
		onkeydown: function (ev) {
			var enter = ev.key === 'Enter' && !ev.isComposing;
			if (!enter && ev.key !== 'Escape')
				return;
			// Or the same key press would go on to what gets the focus next.
			ev.preventDefault();
			if (!enter)
				ev.target.value = ev.target._was;
			ev.target._byKey = true;
			ev.target.blur();
		},
		onblur: function (ev) {
			var text = ev.target.value.trim(), was = ev.target._was, key = ev.target._byKey;
			ev.target._byKey = false;
			if (was === undefined || text === was)
				o.cancel(key);
			else
				o.save(text, key);
		}
	});
}

// nameText is a name with a pencil beside it. Pressing it gives a field in its
// place, until that is left. o is as for textField, and has a key.
function nameText(A, o) {
	var end = function (byKey) {
		A.edit = '';
		A.refocus = byKey ? o.key : '';
	};
	if (A.edit === o.key)
		return h('span', { key: 'edit ' + o.key, class: 'upg-name', style: '--u-was:' + A.editWidth + 'px' }, textField(Object.assign({}, o, {
			onmount: function (el) {
				el.focus();
				el.select();
			},
			cancel: function (byKey) {
				end(byKey);
				A.draw();
			},
			save: function (text, byKey) {
				end(byKey);
				o.save(text);
			}
		})));
	return h('button', {
		key: 'show ' + o.key, type: 'button', class: 'upg-name-text', disabled: !!o.disabled, title: o.disabled ? null : 'Rename',
		'aria-label': o.label + ': ' + (o.value || o.placeholder),
		onclick: function (ev) { A.set({ edit: o.key, editWidth: ev.currentTarget.offsetWidth }); },
		onmount: function (el) {
			// Someone using the keyboard carries on from here.
			if (A.refocus === o.key) {
				A.refocus = '';
				el.focus();
			}
		}
	}, h('span', { class: o.value ? '' : 'upg-unnamed' }, o.value || o.placeholder), !o.disabled && h('i', { class: 'upg-pencil' }));
}

function choice(o) {
	var open = function (ev) { ev.target._open = true; }, closed = function (ev) { ev.target._open = false; };
	return h('select', {
		class: 'upg-in', value: o.value, disabled: !!o.disabled, 'aria-label': o.label,
		onmousedown: open,
		onkeydown: function (ev) {
			if (ev.key === ' ' || ev.key === 'Enter' || ev.altKey)
				open(ev);
			else if (ev.key === 'Escape' || ev.key === 'Tab')
				closed(ev);
		},
		onblur: function (ev) {
			closed(ev);
			if (o.closed)
				o.closed();
		},
		onchange: function (ev) {
			closed(ev);
			o.save(ev.target.value);
		}
	}, o.options.map(function (x) {
		return h('option', { key: x.value, value: x.value, disabled: !!x.disabled }, x.text);
	}));
}

function checkbox(text, note, on, o) {
	return h('label', { class: 'upg-check' },
		h('input', { type: 'checkbox', checked: on, disabled: !!o.disabled, onchange: function (ev) { o.save(ev.target.checked); } }),
		h('span', null, text, note && h('small', null, note)));
}

function note(kind, kids, buttons) {
	return h('div', { class: 'upg-note upg-' + kind, role: kind === 'bad' ? 'alert' : 'status' },
		h('div', { class: 'upg-grow' }, kids), buttons && h('div', { class: 'upg-buttons' }, buttons));
}

function swatch(colour) {
	return h('i', { class: 'upg-swatch', style: 'background:' + colour });
}

function status(p) {
	return h('span', { class: 'upg-pill upg-' + p.kind }, h('i', { class: 'upg-dot' }), p.text);
}
