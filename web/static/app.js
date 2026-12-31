(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  // a new card or description appears by itself, but never while somebody is typing
  const box = $('[data-live]');
  if (box && window.live) {
    let timer; const again = () => { clearTimeout(timer); timer = setTimeout(() => { const t = $('#say'), f = $('#file'); if (!(t && t.value.trim()) && !(f && f.files.length) && !(document.activeElement && document.activeElement.closest('form.edit'))) location.reload(); }, 250); };
    for (const e of box.dataset.live.split(' ')) live.addEventListener(e, again);
    if (box.dataset.busy) setInterval(again, 2500);
  }
  const pair = $('[data-pair]'); if (pair && window.live) live.addEventListener('paired', () => location.assign('/app/devices'));
  const file = $('#file'); if (file) file.onchange = () => { $('#filename').textContent = file.files.length ? file.files[0].name : 'Photo or recording'; $('#say').required = !file.files.length; };
  const kind = $('#kind'); if (kind) { const show = () => $$('[data-kind]').forEach(e => { e.hidden = !e.dataset.kind.split(' ').includes(kind.value); $$('input,textarea,select', e).forEach(i => i.disabled = e.hidden); }); kind.onchange = show; show(); }
  // teach by example: tap the words that change
  const words = $('#words'), example = $('[name=example]'), sentence = $('[name=sentence]');
  if (words && example && sentence) {
    let picks = new Map(), text = '';
    const split = () => example.value.trim().split(/\s+/).filter(Boolean), bare = w => w.replace(/[.,!?;:]+$/, '');
    const guess = (list, i) => { const w = bare(list[i]), next = bare(list[i + 1] || '').toLowerCase(), prev = bare(list[i - 1] || '').toLowerCase(); let n = /^[\d.,]+$/.test(w) ? (/^[a-z]+$/.test(next) ? next : 'number') : { to: 'person', with: 'person', on: 'project', at: 'place', in: 'place', for: 'topic' }[prev] || 'text'; while ([...picks.values()].includes(n)) n += '2'; return n; };
    const write = () => { const out = []; split().forEach((w, i) => { if (!picks.has(i)) return out.push(w); if (picks.get(i) !== '') out.push('{' + picks.get(i) + '}'); }); sentence.value = out.join(' '); };
    const draw = () => {
      const list = split(); words.hidden = !list.length; words.replaceChildren();
      list.forEach((w, i) => {
        const b = document.createElement('button'); b.type = 'button'; b.textContent = w; b.setAttribute('aria-pressed', picks.has(i));
        b.onclick = () => { if (picks.has(i)) { picks.delete(i); if (picks.get(i + 1) === '') picks.set(i + 1, guess(list, i + 1)); } else picks.set(i, picks.has(i - 1) ? '' : guess(list, i)); if (picks.has(i) && picks.get(i + 1) && picks.get(i + 1) !== '') picks.set(i + 1, ''); draw(); write(); };
        if (picks.get(i)) { const n = document.createElement('input'); n.value = picks.get(i); n.size = 8; n.setAttribute('aria-label', 'Name of the blank for ' + w); n.oninput = () => { n.value = n.value.toLowerCase().replace(/[^a-z0-9_]/g, '_').replace(/^[^a-z]+/, ''); picks.set(i, n.value || 'text'); write(); }; const s = document.createElement('span'); s.append(b, n); words.append(s); } else words.append(b);
      });
    };
    // read an existing sentence back into the picture
    const read = () => { picks = new Map(); const list = split(), parts = sentence.value.trim().split(/\s+/); let i = 0; parts.forEach((p, k) => { const m = p.match(/^\{([a-z][a-z0-9_]*)\}/); if (!m) { i++; return; } const stop = parts[k + 1]; let first = true; while (i < list.length && (first || (list[i] !== stop && (stop || true)))) { if (!first && list[i] === stop) break; picks.set(i, first ? m[1] : ''); first = false; i++; } }); };
    if (sentence.value && example.value) read(); text = example.value; draw();
    example.oninput = () => { if (example.value !== text) { picks = new Map(); text = example.value; } draw(); write(); };
  }
})();
