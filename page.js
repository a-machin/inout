// Plays what InOut's own window showed (screens/, recorded by
// scripts/site-screens) and shows pieces of it beside the words. The colours
// are names from InOut's themes, so picking a theme recolours all of it.
'use strict';
(() => {
  const id = s => document.getElementById(s);
  const still = matchMedia('(prefers-reduced-motion: reduce)');
  const narrow = matchMedia('(max-width: 59.99rem)');
  const tell = s => { id('tell').textContent = s; };

  // ---- Themes ----

  const dark = matchMedia('(prefers-color-scheme: dark)'), picker = id('picker');
  let picked = false;
  function wear(t) {
    for (const [name, hex] of Object.entries(t.colours)) document.documentElement.style.setProperty('--' + name, hex);
    document.documentElement.style.setProperty('--fade', t.light ? '#fff' : '#000');
    document.documentElement.style.colorScheme = t.light ? 'light' : 'dark';
  }
  const first = () => window.THEMES.find(t => t.id === (dark.matches ? 'dark' : 'light'));
  wear(first());
  const order = [...window.THEMES].sort((a, b) => (a.light - b.light) * (dark.matches ? 1 : -1));
  picker.setAttribute('role', 'radiogroup');
  picker.setAttribute('aria-label', 'Theme');
  picker.innerHTML = order.map(t => {
    const c = t.colours;
    return `<label class="swatch" style="--bg:${c.background};--t:${c.text};--a:${c.accent};--b:${c.border}"><input type="radio" name="theme" value="${t.id}"><span class="lines" aria-hidden="true">${['accent', 'working', 'needsYou', 'done'].map(n => `<i style="background:${c[n]}"></i>`).join('')}</span><span>${t.name}</span></label>`;
  }).join('');
  const mark = () => { picker.querySelector(`[value=${first().id}]`).checked = true; };
  picker.addEventListener('change', e => { const t = window.THEMES.find(t => t.id === e.target.value); picked = true; wear(t); tell(`The page is in ${t.name}.`); });
  dark.addEventListener('change', () => { if (!picked) { wear(first()); mark(); } });
  mark();

  // ---- Drawing a screen ----

  const esc = s => s.replace(/[&<>]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c]);
  // "dim" is a colour behind a box, which the window takes part of the way to
  // black, or to white in a light theme.
  const colour = c => c[0] === '#' ? c : c.startsWith('dim ') ? `color-mix(in srgb, var(--${c.slice(4)}) 70%, var(--fade))` : `var(--${c})`;
  function span([text, style], styles) {
    let [fg, bg, how] = styles[style];
    if (how.includes('i')) [fg, bg] = [bg || 'background', fg || 'text'];
    const css = (fg ? `color:${colour(fg)};` : '') + (bg ? `background:${colour(bg)};` : '');
    const cls = (how.includes('b') ? 'b' : '') + (how.includes('u') ? ' u' : '');
    // An emoji is two characters wide in a terminal, whatever its font thinks.
    const body = esc(text).replace(/\p{Extended_Pictographic}/gu, c => c.length > 1 ? `<i class="emoji">${c}</i>` : c);
    return css || cls ? `<span${cls ? ` class="${cls}"` : ''} style="${css}">${body}</span>` : body;
  }
  // The pieces of a row between two columns.
  function cut(row, x, w) {
    const out = [];
    let at = 0;
    for (let i = 0; i < row.length; i += 2) {
      const text = row[i];
      let keep = '';
      for (const c of text) {
        const wide = c.length > 1 ? 2 : 1;
        if (at >= x && at + wide <= x + w) keep += c;
        at += wide;
      }
      if (keep) out.push([keep, row[i + 1]]);
    }
    return out;
  }
  const words = row => row.filter((_, i) => i % 2 === 0).join('');

  // A piece of a recording in el: w columns from x, and h rows from y.
  class Screen {
    constructor(el) { this.el = el; this.drawn = []; }
    show(rec, { x = 0, y = 0, w = rec.cols, h = rec.rows } = {}) {
      if (rec === this.rec && x === this.x && y === this.y && w === this.w && h === this.h) return this;
      if (h !== this.h || w !== this.w) {
        this.el.style.setProperty('--cols', w);
        this.el.style.setProperty('--rows', h);
        this.el.innerHTML = '<div></div>'.repeat(h);
        this.drawn = [];
      }
      if (rec !== this.rec) this.drawn = [];
      Object.assign(this, { rec, x, y, w, h, next: 0, rows: [] });
      return this;
    }
    at(ms) {
      const { frames } = this.rec;
      if (this.next && frames[this.next - 1].at > ms) { this.next = 0; this.rows = []; }
      while (this.next < frames.length && (this.next === 0 || frames[this.next].at <= ms)) Object.assign(this.rows, frames[this.next++].rows);
      for (let i = 0; i < this.h; i++) {
        const row = this.rows[this.y + i];
        if (!row || this.drawn[i] === row) continue;
        this.drawn[i] = row;
        this.el.children[i].innerHTML = cut(row, this.x, this.w).map(p => span(p, this.rec.styles)).join('');
      }
      return this;
    }
  }
  const rowsAt = (rec, ms) => { const rows = []; for (const f of rec.frames) { if (f.at > ms && rows.length) break; Object.assign(rows, f.rows); } return rows; };
  const rowWith = (rec, ms, text) => rowsAt(rec, ms).findIndex(r => words(r).includes(text));

  // Each recording is loaded as what needs it comes near.
  const S = (window.SCREENS ||= {}), loading = {};
  const load = n => S[n] ? Promise.resolve() : loading[n] ||= new Promise((done, failed) => {
    const s = document.createElement('script');
    s.src = `screens/${n}.js`;
    s.onload = done;
    s.onerror = () => { delete loading[n]; s.remove(); failed(new Error(n)); };
    document.head.append(s);
  });
  const near = (el, then) => new IntersectionObserver((es, watch) => { if (es.some(e => e.isIntersecting)) { watch.disconnect(); then(); } }, { rootMargin: '900px' }).observe(el);

  // ---- The window at the top ----

  // What can be tried. Each plays part of a recording: from one moment to
  // another, each a mark in it or milliseconds.
  const DAY = [
    [0, 'You ask for two things in one sentence.'],
    ['plan', 'It shows how it would split them, and waits for your go.'],
    [11500, 'Each job gets its own session, working side by side.'],
    [16000, 'Think of something else? Just say so.'],
    [22000, 'Ask how it\'s going whenever you like.'],
    ['asked', 'One question is yours. Pick an answer:'],
    ['sent', 'Sent, with five seconds to take it back.'],
    ['told', 'The answer goes to the session, and the work carries on.'],
    ['merged', 'Tested and merged. It asks before it pushes.'],
    ['pushed', 'Done. What\'s next?'],
  ];
  const TRIES = {
    hand: { name: 'Hand over a job', what: 'day', from: 0, to: 28300, says: DAY },
    answer: { name: 'Answer a question', what: 'day', from: 28300, to: 'end', says: DAY },
    slider: { name: 'Turn the slider', what: 'slider', from: '2', to: '2', says: [[0, 'How much your project settles without you is yours to set.']] },
    projects: { name: 'Switch project, ask where it is', what: 'projects', from: 0, to: 'end', says: [
      [0, 'Three projects, each with its own main agent.'], ['picker', 'Two keys, and the start of a name.'],
      ['there', 'You\'ve been away from this one. Ask where it got to.'], ['forum', 'Its forum has what the sessions told each other.']] },
  };
  const SPEED = 1.5;
  const stage = new Screen(id('stage')), strip = new Screen(id('strip'));
  const SESSIONS = { x: 31, w: 35 };
  let tab = 'hand', clock = 0, playing = false, answer = '', stop = '2', seen = true, last = 0, caption = '', buttons = '';
  // Until something is pressed, it goes on from handing over a job to the question.
  let story = true;
  const size = () => narrow.matches ? 'phone' : 'wide';
  const names = (which = answer || 'fewest') => TRIES[tab].what === 'day' ? [`${size()}-${which}`, ...narrow.matches ? ['lists-' + which] : []] : [`${size()}-${TRIES[tab].what}`];
  const needs = which => Promise.all(names(which).map(load));
  const rec = () => names().every(n => S[n]) && S[names()[0]];
  const when = (r, t) => typeof t === 'number' ? t : t === 'told' ? r.marks.sent + 6000 : t === 'merged' ? r.marks.end - 8000 : t === 'pushed' ? r.marks.end - 1500 : r.marks[t] ?? 0;
  const asking = () => tab === 'answer' && !answer && rec() && clock >= rec().marks.asked;
  const over = () => clock >= when(rec(), TRIES[tab].to);

  id('tries').innerHTML = Object.entries(TRIES).map(([k, t]) => `<button type="button" data-try="${k}">${t.name}</button>`).join('');
  function draw() {
    for (const b of id('tries').children) b.setAttribute('aria-pressed', b.dataset.try === tab);
    const r = rec();
    if (!r) return;
    const t = TRIES[tab], ms = tab === 'slider' ? r.marks[stop] : Math.min(clock, when(r, t.to));
    stage.show(r).at(ms);
    id('strip').hidden = t.what !== 'day';
    if (narrow.matches && t.what === 'day') {
      const w = S[names()[1]];
      strip.show(w, { ...SESSIONS, y: rowWith(w, ms, 'SESSIONS '), h: 5 }).at(ms);
    }
    const now = t.says.findLast(([at]) => ms >= when(r, at))[1];
    if (now !== caption) id('caption').textContent = caption = now;
    const want = tab === 'slider' ? '<label id="stops"><span class="hidden">How much is settled without you</span><input type="range" min="1" max="4" step="1"><span aria-hidden="true"><i>Nothing</i><i>Everything it can</i></span></label>'
      : asking() ? '<button type="button" data-do="fewest" class="go"><kbd>1</kbd> Fewest to buy</button><button type="button" data-do="highest"><kbd>2</kbd> Highest rated</button>'
      : `<button type="button" data-do="play">${over() ? 'Play again' : playing ? 'Pause' : 'Play'}</button>`;
    if (want !== buttons) {
      const had = id('controls').contains(document.activeElement);
      id('controls').innerHTML = buttons = want;
      if (tab === 'slider') id('controls').querySelector('input').value = stop;
      else if (had) id('controls').firstElementChild.focus({ preventScroll: true });
    }
    id('stage').classList.toggle('asks', !!asking());
  }
  const fail = () => { id('caption').textContent = caption = "That didn't load. Press it to try again."; };
  async function go(k, play = !still.matches) {
    tab = k;
    answer = '';
    playing = false;
    draw();
    await needs();
    if (tab !== k) return;
    const t = TRIES[k], r = rec();
    // Without motion it shows where each one gets to.
    clock = when(r, play ? t.from : k === 'answer' ? 'asked' : k === 'projects' ? 'told' : t.to);
    if (k === 'projects' && !play) clock = r.marks.told;
    playing = play && k !== 'slider';
    draw();
    if (k === 'answer') needs('highest').catch(() => {});
  }
  async function reply(which) {
    if (!asking()) return;
    await needs(which).catch(() => { which = 'fewest'; });
    if (!asking()) return;
    story = false;
    answer = which;
    clock = still.matches ? rec().marks.end : rec().marks.asked;
    playing = !still.matches;
    draw();
  }
  function tick(now) {
    const by = Math.min(now - last, 250);
    last = now;
    if (playing && seen && !document.hidden && rec() && !asking()) {
      clock += by * SPEED;
      if (tab === 'answer' && !answer) clock = Math.min(clock, rec().marks.asked);
      if (over()) {
        if (story && tab === 'hand') { go('answer'); } else playing = false;
      }
      draw();
    }
    requestAnimationFrame(tick);
  }
  id('tries').addEventListener('click', e => {
    const k = e.target.dataset.try;
    if (!k) return;
    story = false;
    const row = id('tries'), b = e.target; // on a phone they're one row that scrolls
    row.scrollTo({ left: b.offsetLeft - (row.clientWidth - b.offsetWidth) / 2, behavior: still.matches ? 'auto' : 'smooth' });
    go(k).catch(fail);
  });
  id('controls').addEventListener('input', e => {
    stop = e.target.value;
    draw();
  });
  id('controls').addEventListener('click', e => {
    const b = e.target.closest('[data-do]');
    if (!b) return;
    if (b.dataset.do !== 'play') return reply(b.dataset.do);
    if (over()) return go(tab, true).catch(fail);
    playing = !playing;
    draw();
  });
  // The options in the window can be pressed too.
  id('stage').addEventListener('click', e => {
    const row = e.target.closest('#stage > div');
    if (!row || !asking()) return;
    const all = [...id('stage').children], i = all.indexOf(row);
    const one = all.findIndex(r => r.textContent.includes('1 Fewest')), two = all.findIndex(r => r.textContent.includes('2 Highest'));
    if (i >= two && two > 0 && i < two + 4) reply('highest');
    else if (i >= one && one > 0 && i < two) reply('fewest');
  });
  new IntersectionObserver(es => { seen = es.at(-1).isIntersecting; }, { threshold: .1 }).observe(id('stage'));
  narrow.addEventListener('change', () => needs().then(draw, fail));
  go('hand').catch(fail);
  requestAnimationFrame(now => { last = now; tick(now); });

  // ---- Pieces of it, beside the words ----

  // From the row with one text to the row with another, or a number of rows, at a
  // moment that's so long after a mark.
  function piece(el, rec, [mark, more], from, to, { x = 0, w = rec.cols, up = 0 } = {}) {
    const ms = (rec.marks[mark] || 0) + more, rows = rowsAt(rec, ms).map(words);
    const y = from ? Math.max(0, rows.findIndex(r => r.includes(from)) - up) : 0;
    const h = !from ? rec.rows : typeof to === 'number' ? to : rows.findLastIndex(r => r.includes(to)) - y + 1;
    (el.screen ||= new Screen(el)).show(rec, { x, w, y, h }).at(ms);
  }
  const PIECES = {
    agents: ['fewest', ['', 27500], '', 0],
    question: ['fewest', ['asked', 0], 'Decisions · 1', '╰'],
    answer: ['fewest', ['sent', 900], '◆ Decisions', '╰'],
    settings: ['settings', ['', 4900], 'First key of a shortcut', 18],
    projects: ['projects', ['told', 0], '', 0],
    forum: ['projects', ['end', 0], 'Garden notes › Forum', 13],
  };
  for (const [name, [what, ...rest]] of Object.entries(PIECES)) {
    const el = id('pic-' + name);
    const show = async () => {
      const whole = !rest[1];
      const n = what === 'settings' ? 'wide-settings' : `${narrow.matches ? 'phone' : whole || what === 'projects' ? 'wide' : 'mid'}-${what}`;
      await load(n);
      piece(el, S[n], ...rest, what === 'settings' ? { x: 38, w: 50 } : name === 'forum' && !narrow.matches ? { x: 66, w: 82 } : {});
    };
    near(el, () => { show().catch(() => {}); narrow.addEventListener('change', () => show().catch(() => {})); });
  }

  // ---- How much it decides ----

  // Each with the step from which a session settles it by itself: 5 is never
  // (internal/builtin/decisions/threshold).
  const SAMPLES = [['What to call the new file', 2], ['What an expired sign-in shows', 3], ['Which recipes come first', 3], ['Deleting the old photos', 4], ['Pushing to GitHub', 5]];
  const STEPS = ['Nothing', 'The easy ones', "All but what's hard to undo", 'Everything it can'];
  const TELLS = [['notification', 'show a message'], ['card', 'leave a card up'], ['box', 'put up a box']];
  const range = id('range'), trust = new Screen(id('pic-trust'));
  let moment = '2';
  id('sift').innerHTML = SAMPLES.map(([t]) => `<li><span>${t}</span><b></b></li>`).join('');
  id('tells').innerHTML = TELLS.map(([k, t]) => `<button type="button" data-tell="${k}" aria-pressed="${k === 'card'}">${t}</button>`).join('');
  async function drawTrust() {
    drawSift();
    const n = narrow.matches ? 'phone-slider' : 'mid-slider';
    await load(n);
    const r = S[n], ms = r.marks[moment];
    const rows = rowsAt(r, ms).map(words), y = rows.findIndex(t => t.includes('Every session in')), x = rows[y].indexOf('╭', 1);
    const bottom = rows.findIndex((t, i) => i > y && t[x] === '╰');
    trust.show(r, { x, y, w: rows[bottom].indexOf('╯', x) - x + 1, h: bottom - y + 1 }).at(ms);
  }
  function drawSift() {
    range.setAttribute('aria-valuetext', STEPS[range.value - 1]);
    [...id('sift').children].forEach((li, i) => { const you = +range.value < SAMPLES[i][1]; li.className = you ? 'you' : ''; li.lastChild.textContent = you ? 'asks you' : 'settles it'; });
  }
  range.addEventListener('input', () => { moment = range.value; drawTrust(); tell(`${STEPS[range.value - 1]}: ${SAMPLES.filter(s => +range.value < s[1]).length} of these ${SAMPLES.length} would reach you.`); });
  id('tells').addEventListener('click', e => {
    const k = e.target.dataset.tell;
    if (!k) return;
    for (const b of id('tells').children) b.setAttribute('aria-pressed', b === e.target);
    moment = k;
    range.value = 2; // where the slider was when this was recorded
    drawTrust();
  });
  drawSift();
  near(id('pic-trust'), () => { drawTrust().catch(() => {}); narrow.addEventListener('change', () => drawTrust().catch(() => {})); });

  // ---- Copying the install line ----

  for (const b of document.querySelectorAll('.copy')) {
    if (!navigator.clipboard) break;
    b.hidden = false;
    b.addEventListener('click', async () => {
      try { await navigator.clipboard.writeText(b.parentElement.querySelector('.command').textContent); b.textContent = 'Copied'; } catch { b.textContent = "Couldn't copy"; }
      setTimeout(() => { b.textContent = 'Copy'; }, 2000);
    });
  }
})();
