(() => {
  'use strict';
  const $ = id => document.getElementById(id), el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text !== undefined) e.textContent = text; return e; };
  const line = d => { const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), p = document.createElementNS('http://www.w3.org/2000/svg', 'path'); s.setAttribute('viewBox', '0 0 24 24'); s.setAttribute('aria-hidden', 'true'); p.setAttribute('d', d); s.append(p); return s; };
  const icon = { check: 'M4 12l5 5L20 6', file: 'M6 2h8l5 5v15H6zM14 2v6h5', mic: 'M12 3a3 3 0 0 0-3 3v6a3 3 0 0 0 6 0V6a3 3 0 0 0-3-3zM5 11a7 7 0 0 0 14 0M12 18v3', cards: 'M4 8h13v13H4zM8 8V4h12v13h-3' };
  const id = () => [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, '0')).join('');
  let me = null, cards = [], at = 0, waiting = [], view = 'stack', mode = 'ask', kind = '', shot = null, timer = 0, offline = false;

  /* ---- what the phone remembers ---- */
  const base = new Promise((ok, no) => { const r = indexedDB.open('thimble', 1); r.onupgradeneeded = () => { r.result.createObjectStore('queue', { keyPath: 'uid' }); r.result.createObjectStore('kept'); }; r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error); });
  const db = async (store, how, f) => { const d = await base; return new Promise((ok, no) => { const t = d.transaction(store, how), r = f(t.objectStore(store)); t.oncomplete = () => ok(r && r.result); t.onerror = t.onabort = () => no(t.error); }); };
  const keep = (k, v) => db('kept', 'readwrite', s => s.put(v, k)).catch(() => {}), kept = k => db('kept', 'readonly', s => s.get(k)).catch(() => null), forget = () => db('kept', 'readwrite', s => s.clear()).catch(() => {});

  class Gone extends Error {}
  const call = async (path, data) => {
    let r;
    try { r = await fetch('/pocket/api/' + path, data ? { method: 'POST', body: data instanceof FormData ? data : new URLSearchParams(data) } : {}); } catch { throw new Gone('No connection'); }
    offline = false;
    const j = await r.json().catch(() => ({}));
    if (!r.ok) { const e = new Error(j.error || 'The server answered with an error. Please try again.'); e.status = r.status; throw e; }
    return j;
  };
  const toast = t => { document.querySelectorAll('.toast').forEach(x => x.remove()); const b = el('div', 'toast', t); b.setAttribute('role', 'status'); document.body.append(b); setTimeout(() => b.remove(), 2600); };

  /* ---- connecting ---- */
  const pairing = note => { me = null; cards = []; $('app').hidden = $('info').hidden = $('write').hidden = true; $('info').hidden = true; $('pair').hidden = false; if (note) $('pairnote').textContent = note; if (!$('phone').value) $('phone').value = /iPhone/.test(navigator.userAgent) ? 'iPhone' : /iPad/.test(navigator.userAgent) ? 'iPad' : /Android/.test(navigator.userAgent) ? 'Android phone' : 'My phone'; };
  let code = decodeURIComponent(location.hash.slice(1)); if (code) history.replaceState(null, '', '/pocket/');
  $('pairform').onsubmit = async e => {
    e.preventDefault(); $('pairerror').textContent = '';
    try { await call('pair', { code: $('code').value, name: $('phone').value, zone: Intl.DateTimeFormat().resolvedOptions().timeZone || '' }); $('code').value = code = ''; await start(); } catch (x) { $('pairerror').textContent = x.message; }
  };
  const lost = async () => { await forget(); pairing('This phone is no longer connected. ' + (waiting.length ? 'What you caught but could not send yet stays here until you connect again.' : 'Connect it again with a new code.')); };
  const trouble = async x => { if (x.status === 401) { await lost(); return true; } if (x instanceof Gone) { offline = true; state(); return true; } return false; };
  const state = () => {
    const n = mine().length; $('wait').hidden = !n; $('wait').textContent = n + (n === 1 ? ' waiting' : ' waiting');
    $('state').textContent = offline ? 'No connection. Keep going.' : me ? me.workspace : '';
    $('talk').disabled = !me || !me.write; $('snap').classList.toggle('off', !me || !me.write); $('photo').disabled = !me || !me.write;
    if (me && !me.write) $('hint').textContent = 'Your role can read, but not add anything.';
  };
  const mine = () => waiting.filter(w => me && w.who === me.who);

  /* ---- sending, now or later ---- */
  const load = async () => { waiting = (await db('queue', 'readonly', s => s.getAll()).catch(() => [])).sort((a, b) => a.at - b.at); state(); };
  const send = async (p, note) => {
    const w = { uid: id(), who: me.who, at: Math.floor(Date.now() / 1000), intent: p.intent, kind: p.kind || 'note', text: p.text || '', name: p.file ? p.file.name || 'file' : '', type: p.file ? p.file.type : '', data: p.file ? await p.file.arrayBuffer() : null };
    try { await db('queue', 'readwrite', s => s.put(w)); } catch { toast('This phone has no room left. Nothing was kept.'); return false; }
    await load(); if (w.intent === 'ask') { at = 0; show('stack'); }
    draw(); await flush();
    if (note) toast(waiting.some(x => x.uid === w.uid) ? 'Kept on this phone' : note);
    return true;
  };
  let busy = false;
  const flush = async () => {
    if (busy || !me) return; busy = true;
    const work = async () => {
      await load();
      for (const w of mine()) {
        if (w.error) continue;
        const f = new FormData(); for (const k of ['uid', 'at', 'intent', 'kind', 'text']) f.set(k, w[k]); if (w.data) f.set('file', new Blob([w.data], { type: w.type }), w.name);
        try { await call('send', f); await db('queue', 'readwrite', s => s.delete(w.uid)); }
        catch (x) { if (x.status === 422 || x.status === 403 || x.status === 413) { w.error = x.message; await db('queue', 'readwrite', s => s.put(w)); toast(x.message); continue; } await trouble(x); break; }
      }
    };
    // two open windows must not send the same thing at the same time; the server also refuses doubles
    try { await (navigator.locks ? navigator.locks.request('thimble-send', work) : work()); } finally { busy = false; }
    await load(); if (me) await refresh();
  };

  /* ---- cards ---- */
  const refresh = async () => {
    clearTimeout(timer);
    if (!me) return;
    try { const j = await call('cards'); const before = cards.length && cards[0].id; cards = j.cards; if (cards.length && cards[0].id !== before && view === 'stack') at = 0; keep('cards', cards); } catch (x) { await trouble(x); }
    if (!me) return;
    state(); draw(); clearTimeout(timer);
    timer = setTimeout(async () => { if (document.hidden) return; mine().some(w => !w.error) ? await flush() : await refresh(); }, offline ? 6000 : cards.some(c => c.status === 'working') ? 900 : 20000);
  };
  const press = async (c, data) => { try { await call('cards/' + c.id, data); } catch (x) { if (await trouble(x)) { if (me) toast('This needs a connection'); return; } toast(x.message); } await refresh(); };
  const stack = () => [...mine().filter(w => w.intent === 'ask').reverse().map(w => ({ local: w, question: w.text || (w.data ? 'A photo or recording' : ''), status: w.error ? 'failed' : 'local', refs: [] })), ...cards];

  const entry = (r, open) => {
    const d = el('div', 'item' + (r.done ? ' off' : ''));
    if (r.kind === 'task') { const t = el('button', 'tick' + (r.done ? ' on' : '')); t.append(line(icon.check)); t.setAttribute('aria-label', r.done ? 'Open again' : 'Tick off'); t.disabled = !me.write; t.onclick = async e => { e.stopPropagation(); try { await call('captures/' + r.id, { do: r.done ? 'open' : 'done' }); r.done = !r.done; d.replaceWith(entry(r, open)); } catch (x) { if (await trouble(x)) toast('This needs a connection'); else toast(x.message); } }; d.append(t); }
    else d.append(line(r.media === 'voice' ? icon.mic : icon.file));
    const b = el('div'), title = r.title || (r.text || r.seen || (r.media === 'photo' ? 'Photo' : 'Voice note')).split('\n')[0], sub = el('small', '', r.when);
    b.append(el('b', '', title)); if (r.dueText) sub.append(', ', el('span', r.late ? 'late' : '', 'due ' + r.dueText)); if (r.author) sub.append(', by ' + r.author); b.append(sub); d.append(b);
    if (r.media === 'photo') { const i = el('img'); i.src = '/pocket/media/' + r.id; i.alt = ''; i.loading = 'lazy'; d.append(i); } else d.append(el('span'));
    if (open) { b.style.cursor = 'pointer'; b.tabIndex = 0; b.setAttribute('role', 'button'); const go = () => open(r, d); b.onclick = go; b.onkeydown = e => { if (e.key === 'Enter') go(); }; }
    return d;
  };

  const face = c => {
    const a = el('article', 'card ' + c.status), box = el('div', 'inner'), foot = el('div', 'foot');
    if (c.question) box.append(el('p', 'said', c.question));
    if (c.local) {
      if (c.local.error) { box.append(el('h2', '', 'Not sent'), el('p', 'words', c.local.error)); const x = el('button', 'chip', 'Remove'); x.onclick = async () => { await db('queue', 'readwrite', s => s.delete(c.local.uid)); await load(); draw(); }; foot.append(el('small'), x); }
      else { box.append(el('h2', '', offline ? 'Waiting for a connection' : 'Sending')); if (offline) box.append(el('p', 'words', 'Thimble asks as soon as the phone is online and this app is open.')); }
      a.append(box, foot); return a;
    }
    if (c.capture && c.media === 'photo') { const i = el('img', 'photo'); i.src = '/pocket/media/' + c.capture; i.alt = 'Your photo'; box.append(i); }
    if (c.status === 'working') { const b = el('div', 'busy'); b.append(el('i'), el('i'), el('i')); b.setAttribute('aria-label', 'Working'); box.append(b); }
    else { if (c.title) box.append(el('h2', '', c.title)); if (c.body) box.append(el('p', 'words', c.body)); }
    if (c.capture && c.media === 'voice') { const s = el('audio'); s.controls = true; s.src = '/pocket/media/' + c.capture; box.append(s); }
    for (const r of c.refs) box.append(entry(r));
    if (c.next) {
      const n = c.next, q = el('div', 'ask' + (n.effect ? '' : ' plain'));
      q.append(el('b', '', n.problem || (c.guess ? 'Is this what you mean?' : n.effect ? 'Send this to ' + n.title.split(' ').slice(1).join(' ') + '?' : n.title)));
      if (n.url) q.append(el('code', '', n.method + ' ' + n.url + (n.head ? '\n' + n.head : ''))); if (n.body) q.append(el('code', '', n.body));
      box.append(q);
      const no = el('button', 'no', 'No'), yes = el('button', 'yes', n.effect ? 'Yes, send it' : 'Yes, go on'); for (const [b, v] of [[no, 'no'], [yes, 'yes']]) b.onclick = () => { no.disabled = yes.disabled = true; press(c, { do: v, step: n.at }); };
      if (me.write) foot.append(no, yes);
    } else if (c.status !== 'working') {
      foot.append(el('small', '', c.when));
      if (c.keepable && me.write) { const k = el('button', 'chip', 'Keep'); k.onclick = async () => { await press(c, { do: 'keep' }); toast('Kept in your journal'); }; foot.append(k); }
      const x = el('button', 'chip', 'Clear'); x.onclick = () => { a.classList.add('gone'); a.style.transform = 'translateY(-60%)'; press(c, { do: 'hide' }); }; foot.append(x);
    }
    a.append(box, foot); return a;
  };
  const empty = () => {
    const a = el('article', 'card'), box = el('div', 'inner'); box.append(el('h2', '', me.write ? 'What is on your mind?' : 'Nothing here yet'));
    if (me.write) { box.append(el('p', 'words', 'Hold the button and say it, or try one of these.')); for (const x of [...me.actions.slice(0, 2).map(y => y.example), 'remind me to call home tomorrow at 9']) { const b = el('button', 'try', x); b.onclick = () => write(x); box.append(b); } }
    a.append(box); return a;
  };
  let last = '';
  const draw = () => {
    if (!me || view !== 'stack') return;
    const all = stack(); at = Math.max(0, Math.min(at, all.length - 1));
    const sign = JSON.stringify([all.map(c => c.local ? { ...c, local: [c.local.uid, c.local.error] } : c), at, offline]); if (sign === last) return; last = sign;
    const box = $('stack'); box.replaceChildren();
    for (const i of [2, 1]) if (all[at + i]) box.append(el('div', 'card b' + i));
    const top = all.length ? face(all[at]) : empty(); box.append(top); if (all.length > 1) swipe(top, all.length);
  };
  const turn = (step, n) => { const to = at + step; if (to < 0 || to >= n) return false; at = to; draw(); return true; };
  const swipe = (a, n) => {
    let x0 = null, dx = 0;
    a.addEventListener('pointerdown', e => { if (!e.target.closest('button,audio,a')) { x0 = e.clientX; dx = 0; } });
    a.addEventListener('pointermove', e => { if (x0 === null) return; dx = e.clientX - x0; if (Math.abs(dx) > 8) { a.classList.add('drag'); a.style.transform = `translateX(${dx}px) rotate(${dx / 26}deg)`; } });
    const end = () => { if (x0 === null) return; x0 = null; a.classList.remove('drag'); if (Math.abs(dx) > 80 && at + (dx < 0 ? 1 : -1) >= 0 && at + (dx < 0 ? 1 : -1) < n) { a.classList.add('gone'); a.style.transform = `translateX(${dx < 0 ? -120 : 120}%) rotate(${dx < 0 ? -9 : 9}deg)`; setTimeout(() => turn(dx < 0 ? 1 : -1, n), 170); } else a.style.transform = ''; };
    a.addEventListener('pointerup', end); a.addEventListener('pointercancel', end); a.addEventListener('pointerleave', end);
  };
  document.addEventListener('keydown', e => { if (!me || !$('write').hidden || !$('info').hidden || /INPUT|TEXTAREA/.test(document.activeElement.tagName)) return; if (e.key === 'ArrowLeft') turn(-1, stack().length); if (e.key === 'ArrowRight') turn(1, stack().length); });

  /* ---- journal ---- */
  let run = 0;
  const detail = (r, d) => {
    const was = d.querySelector('.detail'); if (was) return was.remove();
    document.querySelectorAll('.detail').forEach(x => x.remove());
    const b = el('div', 'detail'); if (r.media === 'photo') { const i = el('img'); i.src = '/pocket/media/' + r.id; i.alt = r.seen || 'Photo'; b.append(i); } if (r.media === 'voice') { const s = el('audio'); s.controls = true; s.src = '/pocket/media/' + r.id; b.append(s); }
    const t = [r.text, r.seen, r.state === 'working' ? 'The model is reading this…' : r.problem].filter(Boolean).join('\n\n'); b.append(el('div', '', t || (r.media === 'photo' ? 'Stored without a description.' : 'Stored without text.')));
    if (r.mine && me.write) { const row = el('div', 'row'), k = el('button', 'chip', r.kind === 'task' ? 'Make it a note' : 'Make it a task'), x = el('button', 'chip', 'Delete'); const act = async o => { try { await call('captures/' + r.id, o); await list(); } catch (y) { if (await trouble(y)) { if (me) toast('This needs a connection'); } else toast(y.message); } }; k.onclick = () => act({ do: r.kind === 'task' ? 'note' : 'task' }); x.onclick = () => { if (confirm('Delete this entry? This cannot be undone.')) act({ do: 'delete' }); }; row.append(k, x); b.append(row); }
    d.append(b); b.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  };
  const list = async (page = 1) => {
    const n = ++run, box = $('list'), q = $('q').value.trim();
    if (page === 1 && !q && !kind) { const old = await kept('journal'); if (old && n === run && me && !box.childElementCount) box.replaceChildren(...old.map(r => entry(r, detail))); }
    try {
      const j = await call('journal?' + new URLSearchParams({ q, kind, page })); if (n !== run) return;
      if (page === 1) { box.replaceChildren(); if (!q && !kind) keep('journal', j.rows); }
      box.append(...j.rows.map(r => entry(r, detail))); if (!box.childElementCount) box.append(el('p', 'none', q ? 'Nothing matches.' : 'Nothing here yet.'));
      if (j.more) { const b = el('button', 'phrase', 'Older entries'); b.onclick = () => { b.remove(); list(page + 1); }; box.append(b); }
    } catch (x) { if (await trouble(x)) { if (me && !box.childElementCount) box.append(el('p', 'none', 'The journal needs a connection.')); } else toast(x.message); }
  };
  const show = v => { view = v; $('stack').hidden = v !== 'stack'; $('journal').hidden = v === 'stack'; $('flip').setAttribute('aria-label', v === 'stack' ? 'Journal' : 'Cards'); $('flip').replaceChildren(line(v === 'stack' ? 'M4 4h6a2 2 0 0 1 2 2v14a2 2 0 0 0-2-2H4zM20 4h-6a2 2 0 0 0-2 2v14a2 2 0 0 1 2-2h6z' : icon.cards)); if (v === 'journal') list(); else { last = ''; draw(); } };
  $('flip').onclick = () => show(view === 'stack' ? 'journal' : 'stack');
  let typing; $('q').oninput = () => { clearTimeout(typing); typing = setTimeout(list, 250); };
  $('tabs').onclick = e => { const b = e.target.closest('button'); if (!b) return; kind = b.dataset.kind; for (const x of $('tabs').children) x.setAttribute('aria-pressed', x === b); list(); };
  $('mode').onclick = e => { const b = e.target.closest('button'); if (!b) return; mode = b.dataset.mode; for (const x of $('mode').children) x.setAttribute('aria-pressed', x === b); };

  /* ---- typing and photos ---- */
  const write = text => { $('writeerror').textContent = ''; $('text').value = text || ''; $('preview').hidden = !shot; $('text').placeholder = shot ? 'Ask about the photo, or add a few words' : 'What is on your mind?'; $('write').hidden = false; $('text').focus(); };
  const shut = () => { $('write').hidden = true; shot = null; $('photo').value = ''; $('preview').removeAttribute('src'); $('talk').focus({ preventScroll: true }); };
  $('cancel').onclick = shut; $('write').onclick = e => { if (e.target === $('write') && !$('text').value.trim() && !shot) shut(); };
  $('text').onkeydown = e => { if (e.key === 'Escape') shut(); if (e.key === 'Enter' && !e.shiftKey && !/Android|iPhone|iPad/.test(navigator.userAgent)) { e.preventDefault(); $('writeform').requestSubmit($('writeform').querySelector(`[value=${mode === 'ask' ? 'ask' : 'note'}]`)); } };
  $('writeform').onsubmit = async e => {
    e.preventDefault(); const as = (e.submitter && e.submitter.value) || (mode === 'ask' ? 'ask' : 'note'), text = $('text').value.trim();
    if (!text && !shot) { $('writeerror').textContent = 'Write something first.'; return; }
    const p = { intent: as === 'ask' ? 'ask' : 'keep', kind: as === 'task' ? 'task' : 'note', text, file: shot }; shut();
    if (await send(p, as === 'ask' ? '' : as === 'task' ? 'Task added' : 'Kept') && view === 'journal') list();
  };
  // the phone makes the photo smaller before it is sent; this also turns formats such as HEIC into JPEG where the browser can read them
  const small = f => new Promise((ok, no) => { const r = new FileReader(); r.onerror = no; r.onload = () => { const i = new Image(); i.onerror = no; i.onload = () => { const k = Math.min(1, 1600 / Math.max(i.naturalWidth, i.naturalHeight)), c = document.createElement('canvas'); c.width = Math.max(1, Math.round(i.naturalWidth * k)); c.height = Math.max(1, Math.round(i.naturalHeight * k)); const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); g.drawImage(i, 0, 0, c.width, c.height); $('preview').src = c.toDataURL('image/jpeg', .7); c.toBlob(b => b ? ok(new File([b], 'photo.jpg', { type: 'image/jpeg' })) : no(), 'image/jpeg', .85); }; i.src = r.result; }; r.readAsDataURL(f); });
  $('photo').onchange = async () => { const f = $('photo').files[0]; if (!f) return; try { shot = await small(f); write(''); } catch { shot = null; $('photo').value = ''; toast('This browser cannot read the photo'); } };

  /* ---- hold to talk ---- */
  const Speech = window.SpeechRecognition || window.webkitSpeechRecognition, hears = () => Speech && localStorage.getItem('hear') === '1';
  let down = 0, rec = null, y0 = 0, drop = false, clock = 0;
  const hint = t => { $('hint').textContent = t || 'Hold to talk, tap to type'; };
  const calm = () => { clearInterval(clock); $('talk').classList.remove('on', 'drop'); $('talk').style.removeProperty('--loud'); rec = null; };
  const listen = async () => {
    const press = down; $('talk').classList.add('on');
    if (hears()) {
      const s = new Speech(); let words = ''; s.lang = navigator.language; s.interimResults = true; s.continuous = true;
      s.onresult = e => { words = [...e.results].map(r => r[0].transcript).join(' ').replace(/\s+/g, ' ').trim(); hint(words); };
      s.onerror = e => { if (e.error !== 'aborted' && e.error !== 'no-speech') toast(e.error === 'not-allowed' ? 'The microphone is blocked in your browser' : 'The browser did not understand you'); };
      s.onend = () => { const no = drop; calm(); hint(); if (words && !no) send({ intent: mode, text: words }, mode === 'keep' ? 'Kept' : ''); };
      rec = { stop: () => s.stop() }; hint('Listening. Slide up to cancel'); try { s.start(); } catch { calm(); hint(); } return;
    }
    if (!navigator.mediaDevices || !window.MediaRecorder) { calm(); toast(isSecureContext ? 'This browser cannot record' : 'Recording needs an address with HTTPS'); return; }
    let mic; try { mic = await navigator.mediaDevices.getUserMedia({ audio: true }); } catch { calm(); hint(); toast('The microphone is blocked in your browser'); return; }
    if (down !== press) { mic.getTracks().forEach(t => t.stop()); calm(); hint(); toast('The microphone is ready. Hold again'); return; }
    const type = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find(t => MediaRecorder.isTypeSupported(t)) || '', r = new MediaRecorder(mic, { mimeType: type, audioBitsPerSecond: 32000 }), parts = [], t0 = Date.now();
    let ac; try { ac = new AudioContext(); const an = ac.createAnalyser(), buf = new Uint8Array(an.fftSize = 256); ac.createMediaStreamSource(mic).connect(an); clock = setInterval(() => { an.getByteTimeDomainData(buf); const v = Math.max(...buf.map(b => Math.abs(b - 128))) / 128, s = Math.floor((Date.now() - t0) / 1000); $('talk').style.setProperty('--loud', 1.1 + v * .5); hint(`${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}  Slide up to cancel`); if (s >= 120) stop(); }, 100); } catch { /* the level is only decoration */ }
    r.ondataavailable = e => { if (e.data.size) parts.push(e.data); };
    r.onstop = () => { mic.getTracks().forEach(t => t.stop()); if (ac) ac.close(); const no = drop, short = Date.now() - t0 < 600; calm(); hint(); if (no) return toast('Not kept'); if (short) return toast('Hold the button while you speak'); const t = (r.mimeType || type || 'audio/webm').split(';')[0]; send({ intent: mode, text: '', file: new File(parts, 'voice', { type: t }) }, mode === 'keep' ? 'Kept' : ''); };
    r.start(); rec = { stop: () => { if (r.state !== 'inactive') r.stop(); } };
  };
  const stop = () => { if (rec) rec.stop(); };
  let hold;
  const press1 = y => { if (down || !me || !me.write) return; down = Date.now(); y0 = y; drop = false; hold = setTimeout(listen, 230); };
  const release = () => { if (!down) return; const short = Date.now() - down < 230; down = 0; clearTimeout(hold); if (short) { shot = null; write(''); } else stop(); };
  const talk = $('talk');
  talk.addEventListener('pointerdown', e => { if (e.button) return; e.preventDefault(); try { talk.setPointerCapture(e.pointerId); } catch { /* not supported */ } press1(e.clientY); });
  talk.addEventListener('pointermove', e => { if (!down) return; drop = y0 - e.clientY > 90; talk.classList.toggle('drop', drop); });
  talk.addEventListener('pointerup', release); talk.addEventListener('pointercancel', () => { drop = true; if (down) { clearTimeout(hold); down = 0; stop(); } });
  talk.addEventListener('contextmenu', e => e.preventDefault());
  talk.addEventListener('keydown', e => { if (e.key === ' ' && !e.repeat) { e.preventDefault(); press1(0); } if (e.key === 'Enter') { e.preventDefault(); shot = null; write(''); } });
  talk.addEventListener('keyup', e => { if (e.key === ' ') { e.preventDefault(); release(); } });

  /* ---- settings ---- */
  const info = () => {
    $('infoname').textContent = me.name; $('infowhere').textContent = `${me.device} in ${me.workspace}. ` + (me.model ? 'A language model is connected' + (me.sight ? ' and reads your photos.' : '. It does not read photos.') : 'No language model is connected. Notes, tasks, search, sums and taught actions work without one.');
    const s = $('infosends'), all = waiting; s.replaceChildren(); if (all.length) { s.append(el('h3', '', 'Not sent yet')); for (const w of all) { const d = el('div', 'item'), b = el('div'); b.append(el('b', '', w.text || (w.type.startsWith('image') ? 'Photo' : 'Recording')), el('small', '', new Date(w.at * 1000).toLocaleString() + (w.who === me.who ? '' : ', caught with another account'))); if (w.error) b.append(el('p', '', w.error)); const x = el('button', 'chip', 'Delete'); x.style.color = '#0d2b33'; x.onclick = async () => { if (!confirm('Delete this? It was not sent to the server.')) return; await db('queue', 'readwrite', q => q.delete(w.uid)); await load(); info(); draw(); }; d.append(line(w.type.startsWith('audio') ? icon.mic : icon.file), b, x); s.append(d); } }
    const y = $('infosay'); y.replaceChildren(); for (const a of me.actions) { const b = el('button', 'phrase', '“' + a.example + '”'); b.append(el('small', '', a.name)); b.onclick = () => { $('info').hidden = true; if (me.write) { shot = null; write(a.example); } }; y.append(b); }
    for (const t of ['find …', 'note …', 'remind me to … tomorrow at 9', 'open tasks', '18% of 240']) { const p = el('p', '', '“' + t + '”'); y.append(p); }
    $('infospeech').textContent = me.speech ? 'Your workspace has a speech model that writes down what you say.' : 'No speech model is connected, so a recording is kept as a voice note.'; $('hearrow').hidden = !Speech; $('hear').checked = !!hears(); $('info').hidden = false;
  };
  $('more').onclick = info; $('wait').onclick = info; $('closeinfo').onclick = () => { $('info').hidden = true; }; $('hear').onchange = () => localStorage.setItem('hear', $('hear').checked ? '1' : '0');
  $('leave').onclick = async () => { if (!confirm('Disconnect this phone? Your journal stays on the server.')) return; try { await call('leave', {}); } catch (x) { if (x.status !== 401) { toast('This needs a connection'); return; } } await lost(); };

  /* ---- start ---- */
  const start = async () => {
    await load();
    try { me = await call('me'); keep('me', me); } catch (x) { if (x.status === 401) { await forget(); pairing(); if (code) { $('code').value = code.slice(0, 4) + ' ' + code.slice(4, 8); $('pairnote').textContent = 'The code is filled in. Connect only if you just created it in your own panel.'; } return; } me = await kept('me'); offline = true; cards = (await kept('cards')) || []; if (!me) { pairing('There is no connection. Open this page again when the phone is online.'); return; } }
    if (code && !offline) toast('This phone is already connected');
    $('pair').hidden = true; $('app').hidden = false; state(); last = ''; draw(); await flush();
  };
  addEventListener('online', flush); document.addEventListener('visibilitychange', () => { if (!document.hidden && me) flush(); });
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('/pocket/sw.js', { scope: '/pocket/' }).catch(() => {});
  start();
})();
