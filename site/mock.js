// The mock-up on InOut's page: a few of its parts, drawn in the browser. What
// the agents do is in `world`, on a clock of its own, and what it does by
// itself until you touch it is in `scenes`. Nothing here runs a program, and
// nothing leaves the page.
'use strict';
(() => {
  const root = document.getElementById('mock');
  const caption = document.getElementById('caption');
  const said = document.getElementById('said');
  const play = document.getElementById('play');
  const still = matchMedia('(prefers-reduced-motion: reduce)');
  const touch = matchMedia('(pointer: coarse)');
  const $ = s => root.querySelector(s);
  const esc = s => s.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
  const PHOTOS = 2400;

  // ---- What's going on ----

  const QUESTION = {
    title: 'Which recipes should come first in a search',
    options: [
      { name: 'Fewest things to buy first', does: "I sort by what's missing, so the omelette is first.", good: 'You can cook it now',
        then: '● Good, then the omelette comes before the lasagne.', edit: 'byFewestToBuy(recipes, fridge)' },
      { name: 'Highest rated first', does: 'I sort by stars, so the lasagne is first.', good: 'The best recipes are at the top',
        then: '● Good, then the lasagne comes before the omelette.', edit: 'byStars(recipes)' },
    ],
  };
  const PROJECTS = [{ name: 'Recipe app', repo: 'recipe-app', what: 'Recipes you can cook with what you have.' },
    { name: 'Garden notes', repo: 'garden-notes', what: 'What to do in the garden, and when.' }];

  const begin = () => ({
    clock: 0, due: [], open: 'search', before: '', pane: false, option: 0, chosen: 0, hold: 0, closed: false,
    palette: null, menu: '', toast: '', project: 0, from: 1800, photosAt: 0, photosFrom: 0,
    sessions: {
      search: { name: 'Search by ingredient', project: 0, state: 'working', since: -62, lines: [
        "> let people find a recipe by what's in the fridge", '', '● Read(src/search.ts)', '  ⎿ 212 lines', '',
        "● Search finds the right recipes. It doesn't put them in a useful order yet.", '', '● Edit(src/search.ts)'] },
      photos: { name: 'Photo upload', project: 0, state: 'working', since: -64, lines: [
        '> make the photos load faster', '', "● I'll make a small copy of every photo, so that the list of recipes opens quickly.", '',
        '● Write(scripts/resize.ts)', '  ⎿ Wrote 48 lines', '', '● Bash(npm run resize)', '  ⎿ Resized 1800 of 2400 photos'] },
      login: { name: 'Login page', project: 0, state: 'working', since: -61, lines: [
        '> keep people signed in for a week', '', "● To keep people signed in for a week I need somewhere to keep their sessions. I'll add a table for it.", '',
        '● Write(migrations/007_sessions.sql)', '  ⎿ Wrote 9 lines'] },
      planner: { name: 'Weekly planner', project: 0, state: 'working', since: -66, lines: [
        '> plan a week of dinners', '', '● Read(src/week.ts)', '  ⎿ 140 lines', '', '● Edit(src/week.ts)', '  ⎿ Added 31 lines', '', '● Bash(npm test)'] },
      frost: { name: 'Frost warnings', project: 1, state: 'done', since: -200, lines: [
        '> warn me the evening before a frost', '', '● Edit(src/warnings.ts)', '  ⎿ Added 21 lines', '', '● Bash(npm test)', '  ⎿ 18 passed', '',
        '● You now get a message at six in the evening when a frost is coming, with the plants to cover.'] },
    },
  });
  let s = begin();

  const later = (secs, fn, asks) => s.due.push({ at: s.clock + secs, fn, asks });
  const add = (id, ...lines) => s.sessions[id].lines.push(...lines);
  const set = (id, state) => Object.assign(s.sessions[id], { state, since: s.clock });
  const tell = text => { if (!auto) said.textContent = text; };
  const waits = id => ['asks', 'decides'].includes(s.sessions[id].state);
  // A session blocked on a decision first, then the longest wait.
  const waiting = () => Object.keys(s.sessions).filter(waits).sort((a, b) =>
    (s.sessions[b].state === 'decides') - (s.sessions[a].state === 'decides') || s.sessions[a].since - s.sessions[b].since);

  function needs(id, what) {
    tell(s.sessions[id].name + ' needs you: ' + what);
    if (s.open === id && !s.closed) return;
    s.toast = id;
    later(4, () => { if (s.toast === id) s.toast = ''; });
  }
  function permission(id, command) {
    add(id, '', `● Bash(${command})`, '', '  Run this command?', '    ' + command, '');
    s.sessions[id].command = command;
    set(id, 'asks');
    needs(id, 'permission to run ' + command);
  }
  const world = {
    login: () => permission('login', 'npm run migrate'),
    search: () => {
      add('search', '  ⎿ Added 6 lines', '', "● How should the recipes be ordered? I've put the question in the decisions pane.");
      set('search', 'decides');
      needs('search', QUESTION.title);
    },
    photos: () => {
      add('photos', '', '● Every photo has a small copy. They need to go up to the site.');
      permission('photos', 'npm run upload');
    },
  };

  // Starts over, with when each session stops to ask.
  function reset(asks) {
    s = begin();
    for (const [id, at] of Object.entries(asks)) later(at, world[id], id);
    s.photosAt = asks.photos;
  }
  // With nothing waiting for you, the next one to ask does it soon.
  function hurry() {
    const next = s.due.filter(d => d.asks).sort((a, b) => a.at - b.at)[0], soon = s.clock + 5;
    if (auto || !next || next.at <= soon || waiting().length) return;
    if (next.asks === 'photos') Object.assign(s, { from: resized(), photosFrom: s.clock, photosAt: soon });
    next.at = soon;
  }

  // ---- What you can do ----

  function go(id) {
    if (id !== s.open) s.before = s.open;
    Object.assign(s, { open: id, project: s.sessions[id].project, pane: false, palette: null, menu: '' });
    if (s.toast === id) s.toast = '';
    tell('Opened ' + s.sessions[id].name);
  }
  function goToNeeds() {
    const all = waiting(), next = all[(all.indexOf(s.open) + 1) % all.length];
    if (next) go(next); else tell('Nothing needs you');
  }
  function step(by) {
    const ids = Object.keys(s.sessions).filter(id => s.sessions[id].project === s.project);
    go(ids[(ids.indexOf(s.open) + by + ids.length) % ids.length]);
  }
  function back() { if (s.before) go(s.before); }
  const asked = () => s.open === 'search' && s.sessions.search.state === 'decides';
  const held = () => s.open === 'search' && s.hold > 0;
  function permit(yes) {
    const id = s.open, t = s.sessions[id];
    if (t.state !== 'asks') return;
    add(id, `  ❯ ${yes ? '1. Yes' : '2. No, and tell Claude what to do differently'}`, '');
    if (!yes) {
      add(id, "● I haven't run it, so nothing has changed.");
      set(id, 'done');
      tell('Answered no. ' + t.name + ' has stopped.');
      hurry();
      return;
    }
    set(id, 'working');
    tell('Answered yes. ' + t.name + ' carries on.');
    hurry();
    if (id === 'login') {
      later(1, () => add(id, '  ⎿ Ran 1 migration', '', '● The table is there. Now the login page can use it.'));
      later(2, () => add(id, '', '● Edit(src/login.ts)', '  ⎿ Added 12 lines, removed 3 lines'));
    } else {
      later(1.5, () => add(id, '  ⎿ Uploaded 2400 photos'));
      later(2.5, () => { add(id, '', '● The list of recipes uses the small copies now.'); set(id, 'done'); });
    }
  }
  function decisions() {
    Object.assign(s, { pane: !s.pane, palette: null, menu: '', option: 0 });
    tell(!s.pane ? 'Back in the session' : asked() ? QUESTION.title + '? ' + optionSaid() : 'No decisions pending');
  }
  const optionSaid = () => `Option ${s.option + 1} of ${QUESTION.options.length}: ${QUESTION.options[s.option].name}`;
  function choose(i) {
    if (!asked()) return;
    s.option = Math.max(0, Math.min(QUESTION.options.length - 1, i));
    tell(optionSaid());
  }
  function answer() {
    if (!s.pane || !asked()) return;
    const o = QUESTION.options[s.option], mine = s.hold = s.clock + 5;
    s.chosen = s.option;
    set('search', 'working');
    tell('Answered: ' + o.name + '. You can undo it for 5 seconds.');
    later(5, () => {
      if (s.hold !== mine) return;
      s.hold = 0;
      if (s.open === 'search') s.pane = false;
      add('search', '', '> You answered: ' + o.name, '', o.then, '', '● Edit(src/search.ts)');
      tell('The agent got your answer and carries on.');
      hurry();
      later(1, () => add('search', '    21 - return recipes.filter(r => r.has(item))', '    21 + return ' + o.edit));
    });
  }
  function undo() {
    if (!held()) return;
    s.hold = 0;
    set('search', 'decides');
    tell('Undone. The question waits for you again.');
  }
  function palette() {
    Object.assign(s, { palette: s.palette ? null : { q: '', at: 0 }, menu: '' });
    draw();
    if (s.palette && !auto) $('.palette input').focus();
  }
  function shut() {
    Object.assign(s, { closed: true, palette: null, menu: '', pane: false, toast: '' });
    tell('The window is closed. The agents carry on.');
    draw();
    if (!auto) $('.shell input').focus();
  }
  // A new window opens on what has waited longest.
  function reopen() {
    s.closed = false;
    const first = waiting()[0];
    if (first) go(first);
    s.toast = '';
  }

  const ACTIONS = [['Go to what needs you', goToNeeds, '^b g'], ['Next session', () => step(1), '^b n'], ['Previous session', () => step(-1), '^b p'],
    ["This session's decisions", decisions, '^b i'], ['Close the window, leave everything running', shut, '^b d']];
  function found() {
    const q = s.palette.q.trim().toLowerCase(), hit = n => n.toLowerCase().includes(q), all = [];
    for (const [id, t] of Object.entries(s.sessions)) if (hit(t.name)) all.push({ group: 'SESSIONS', name: t.name + ' · ' + PROJECTS[t.project].name, id, run: () => go(id) });
    PROJECTS.forEach((p, i) => { if (hit(p.name)) all.push({ group: 'PROJECTS', name: p.name, run: () => go(i ? 'frost' : 'search') }); });
    for (const [name, run, key] of ACTIONS) if (hit(name)) all.push({ group: 'ACTIONS', name, key, run });
    return all;
  }
  function pick(i) {
    const hit = found()[i];
    if (!hit) return;
    s.palette = null;
    hit.run();
  }

  // ---- Keys ----

  const MENU = { g: goToNeeds, G: back, n: () => step(1), p: () => step(-1), i: decisions, ':': palette, '/': palette, d: shut, Tab: back };
  const MENU_WORDS = [['g', 'Go to what needs you'], ['G', 'Back to where you were'], ['n', 'Next session'], ['p', 'Previous session'],
    ['i', "This session's decisions"], ['/', 'Find something'], ['d', 'Close the window, leave everything running']];

  // True when the key was one of the mock-up's.
  function key(e) {
    const ctrl = e.ctrlKey && !e.metaKey;
    if (s.closed || e.key === 'Shift' || e.key === 'Control' || e.key === 'Alt') return false;
    if (ctrl && e.shiftKey && e.code === 'KeyG') return goToNeeds(), true;
    if (ctrl && e.shiftKey && e.code === 'KeyD') return decisions(), true;
    if (ctrl && e.altKey && e.code === 'KeyP') return palette(), true;
    if (ctrl && !e.shiftKey && !e.altKey && e.code === 'KeyB') return Object.assign(s, { menu: s.menu ? '' : 'key', palette: null }), true;
    if (ctrl || e.metaKey || e.altKey) return false;
    if (s.menu) {
      // Tab is a key of the menu's only after ctrl+b, so it can still leave one you clicked open.
      const keyed = s.menu === 'key';
      s.menu = '';
      if (e.key === 'Tab' && (e.shiftKey || !keyed)) return false;
      if (MENU[e.key]) MENU[e.key]();
      return true;
    }
    if (s.palette) {
      const n = found().length;
      if (e.key === 'Escape') s.palette = null;
      else if (e.key === 'ArrowDown') s.palette.at = Math.min(n - 1, s.palette.at + 1);
      else if (e.key === 'ArrowUp') s.palette.at = Math.max(0, s.palette.at - 1);
      else if (e.key === 'Enter') pick(s.palette.at);
      else return false;
      return true;
    }
    if (e.key === 'Tab') return false;
    if (s.pane) {
      if (e.key === 'Escape') decisions();
      else if (e.key === 'ArrowDown' || e.key === 'j') choose(s.option + 1);
      else if (e.key === 'ArrowUp' || e.key === 'k') choose(s.option - 1);
      else if (e.key === 'Enter') answer();
      else if (e.key === 'u') undo();
      else return false;
      return true;
    }
    if (s.sessions[s.open].state === 'asks') {
      if (e.key === '1' || e.key === 'Enter') return permit(true), true;
      if (e.key === '2') return permit(false), true;
    }
    return false;
  }

  // ---- Drawing ----

  const spin = '<i class="spin" aria-hidden="true"></i>';
  const cap = k => `<span class="cap">${k}</span>`;
  const button = (act, arg, cls, body) => `<button type="button" class="${cls}" data-act="${act}" data-arg="${arg}">${body}</button>`;
  function symbol(t) {
    if (t.state === 'working') {
      const secs = s.clock - t.since;
      return `<span class="w">${spin}${secs < 60 ? Math.floor(secs) + 's' : Math.floor(secs / 60) + 'm'}<span class="hidden"> working</span></span>`;
    }
    const [c, mark, word] = { asks: ['n', '●', 'needs you'], decides: ['n', '◆', 'has a question for you'], done: ['d', '✓', 'finished'] }[t.state];
    return `<span class="${c}"><span aria-hidden="true">${mark}</span><span class="hidden"> ${word}</span></span>`;
  }
  function counts(project) {
    const of = state => Object.values(s.sessions).filter(t => t.project === project && t.state === state).length;
    const w = of('working'), a = of('asks'), d = of('decides');
    return (w ? `<span class="w">${spin}${w}</span> ` : '') + (a ? `<span class="n">●${a}</span> ` : '') + (d ? `<span class="n">◆${d}</span>` : '') || '<span class="d">✓</span>';
  }
  const SHELL = `<div class="shell"><form><label for="sh">$</label><input id="sh" aria-label="Shell. Type inout to open the window again" autocomplete="off" autocapitalize="off" spellcheck="false"></form>${button('reopen', '', 'act', 'Type <b>inout</b> for me')}</div>`;
  const APP = `<div class="app"><div class="top"><p class="logo"><b aria-hidden="true">⇄</b> <span>InOut</span></p>${button('palette', '', '', `⌕ Search <span class="cap keyonly">^⌥p</span>`)}<span class="count"></span></div>
    <div class="list projects"></div><div class="list sessions"></div>
    <div class="session"><div class="pane term"><p class="title"></p><div class="out" tabindex="-1"></div></div><div class="pane strip"></div></div>
    <div class="bottom"></div></div><div class="layer"></div><div class="finder"></div>`;

  // Draws only what changed, so a button keeps the focus.
  const drawn = new Map();
  function put(sel, html) {
    if (drawn.get(sel) === html) return false;
    drawn.set(sel, html);
    const el = $(sel), had = el.contains(document.activeElement) && document.activeElement.dataset;
    el.innerHTML = html;
    if (had) (had.act && el.querySelector(`[data-act="${had.act}"][data-arg="${had.arg}"]`) || root).focus({ preventScroll: true });
    return true;
  }
  let shape = '';
  function draw() {
    const want = s.closed ? 'shell' : 'app';
    if (shape !== want) {
      const had = root.contains(document.activeElement);
      shape = want;
      drawn.clear();
      root.innerHTML = s.closed ? SHELL : APP;
      if (had) root.focus({ preventScroll: true });
    }
    if (s.closed) return;
    const t = s.sessions[s.open], p = PROJECTS[s.project], all = waiting(), ids = Object.keys(s.sessions);
    const working = ids.filter(id => s.sessions[id].state === 'working').length;
    put('.count', working ? `${spin} ${working}<span class="keyonly"> session${working > 1 ? 's' : ''}</span> working` : '');
    put('.projects', '<p class="head">PROJECTS</p>' + PROJECTS.map((q, i) => `<p class="repo ${i ? 'garden' : ''}">▾ ${q.repo}</p>` +
      button('project', i, 'row' + (i === s.project ? ' open' : ''), `<span class="label">${q.name}</span><span class="state">${counts(i)}</span>`)).join(''));
    const here = ids.filter(id => s.sessions[id].project === s.project);
    put('.sessions', `<p class="head">PROJECT</p><p class="name">${p.name}</p><p class="what">${p.what}</p><p class="head">SESSIONS ${here.length}</p>` + here.map((id, i) =>
      button('go', id, 'row' + (waits(id) ? ' waits' : '') + (id === s.open ? ' open' : ''),
        `<span class="num">${i + 1}</span><span class="label">${s.sessions[id].name}</span><span class="state">${symbol(s.sessions[id])}</span>`)).join(''));
    put('.term .title', `<span class="m">${p.repo} › ${p.name} › </span>${t.name}`);
    $('.term').classList.toggle('on', !s.pane);
    let out = esc(t.lines.join('\n'));
    if (s.open === 'photos') out = out.replace(/Resized \d+/, 'Resized ' + resized());
    if (t.state === 'asks') out += '\n' + button('permit', 1, 'pick', '  ❯ 1. Yes') + button('permit', 2, 'pick', '    2. No, and tell Claude what to do differently');
    else out += '\n' + (s.pane ? '' : '<span class="cursor"></span>');
    const moved = put('.out', out);
    // Kept at the end, as the strip under it takes more or less room.
    if (put('.strip', strip()) || moved) $('.out').scrollTop = 1e6;
    $('.strip').classList.toggle('on', s.pane);
    put('.bottom', s.pane ? paneKeys() : `${button('menu', '', '', cap('^b') + ' more keys')}${s.before ? button('back', '', 'extra', cap('^b tab') + ' previous session') : ''}<span class="right n">` +
      (all.length ? button('needs', '', 'n', `● ${all.length} need${all.length > 1 ? '' : 's'} you <span class="keyonly">${cap('^⇧g')}</span><span class="touch">·</span> go to it`) : '') + '</span>');
    const on = s.toast && s.sessions[s.toast];
    put('.layer', (on && !s.palette ? button('go', s.toast, 'toast', `<span class="n">${on.state === 'decides' ? '◆' : '●'} <b>${on.name}</b> · needs you</span><br><span class="m">${on.state === 'decides' ? QUESTION.title : 'Claude needs your permission to run ' + on.command}</span>`) : '') +
      (s.menu ? `<div class="over menu">${MENU_WORDS.map(([k, w]) => button('key', k, '', `<span class="cap">${k}</span>${w}`)).join('')}</div>` : ''));
    finder();
  }
  const resized = () => s.sessions.photos.state !== 'working' || s.clock >= s.photosAt ? PHOTOS
    : Math.floor((s.from + (PHOTOS - s.from) * (s.clock - s.photosFrom) / (s.photosAt - s.photosFrom)) / 4) * 4;
  const paneKeys = () => (held() ? button('undo', '', '', cap('u') + ' undo')
    : asked() ? `<span class="extra keyonly">${cap('j/k')} options</span>${button('send', '', '', cap('⏎') + ' send')}` : '') +
    button('pane', '', '', cap('esc') + ' back to Claude');
  function strip() {
    if (held() && s.pane) return `<p class="title">◆ Decisions</p><p class="n">↺ ${Math.max(1, Math.ceil(s.hold - s.clock))}s</p><p><b>${QUESTION.title}</b></p><p>You: ${QUESTION.options[s.chosen].name}</p>` + button('undo', '', 'act', cap('u') + ' undo');
    if (!asked()) return `<p class="title">◆ Decisions</p>` + button('pane', '', 'ask m', `<span>${held() ? 'Your answer goes in ' + Math.ceil(s.hold - s.clock) + 's' : 'None pending'}</span><span class="keyonly">${cap('^⇧d')} view decisions</span>`);
    if (!s.pane) return `<p class="title">◆ Decisions · 1 waiting</p>` + button('pane', '', 'ask', `<span><span class="n">◆</span> ${QUESTION.title}</span><span>${cap('^⇧d')} answer</span>`);
    return `<p class="title">◆ Decisions · 1 waiting</p><p><b>${QUESTION.title}</b></p><dl><dt>EXAMPLE</dt><dd>Someone has eggs and spinach. An omelette needs nothing else, and a lasagne needs six more things.</dd></dl>` +
      QUESTION.options.map((o, i) => button('option', i, 'option' + (i === s.option ? ' on' : ''),
        `<span class="hidden">${i === s.option ? 'Chosen: ' : ''}</span>${i === s.option ? '›' : '&nbsp;'} ${i + 1} ${o.name}${i ? '' : ' <span class="d">Suggested</span>'}<small>${o.does}<br><span class="d">+</span> ${o.good}</small>`)).join('') +
      button('send', '', 'act', `Send ${s.option + 1} ${cap('⏎')}`);
  }
  // The box you type in stays as it is while the list under it changes.
  function finder() {
    if (!s.palette) { put('.finder', ''); drawn.delete('.found'); return; }
    if (put('.finder', '<div class="over palette"><label><span aria-hidden="true">⌕</span><input aria-label="Search sessions, projects and commands" placeholder="Search sessions, projects and commands" autocomplete="off" autocapitalize="off" spellcheck="false"></label><div class="found"></div></div>')) drawn.delete('.found');
    const input = $('.palette input');
    if (input.value !== s.palette.q) input.value = s.palette.q;
    let group = '';
    const html = found().map((h, i) => {
      const head = h.group === group ? '' : `<p class="head">${group = h.group}</p>`;
      return head + button('pick', i, 'hit' + (i === s.palette.at ? ' on' : ''), `<span>${esc(h.name)}</span><span class="m">${h.id ? symbol(s.sessions[h.id]) : h.key || ''}</span>`);
    }).join('');
    if (put('.found', html || '<p class="what m" style="padding:0 .6rem">Nothing called that in this mock-up</p>') && s.palette.at) $('.hit.on')?.scrollIntoView({ block: 'nearest' });
  }

  // ---- Playing by itself ----

  const typed = (text, at, into) => [...text].map((c, i) => [at + i * .2, null, () => into(text.slice(0, i + 1))]);
  const query = q => { s.palette.q = q; s.palette.at = 0; };
  // A step is when it happens (seconds, or what it waits for), its words, what it
  // does, and its words for a screen you touch.
  const LATE = { login: 16, search: 24, photos: 38 };
  const scenes = {
    needs: { asks: { ...LATE, login: 2.5 }, start: 'search', length: 12.5, steps: [
      [0, 'Four agents working at once'], [() => waits('login'), 'One needs you, so it turns purple'],
      [5.5, 'ctrl+shift+g takes you to it', goToNeeds, 'One tap takes you to it'], [8, 'Answer, and it carries on', () => permit(true)]] },
    answer: { asks: { ...LATE, search: 1, login: 20 }, start: 'search', length: 17, steps: [
      [0, 'An agent has a question for you'], [3.5, 'ctrl+shift+d opens it', decisions, 'A tap opens it'],
      [7.5, 'enter sends the answer, after 5 seconds to undo', answer, 'Send it, with 5 seconds to undo'],
      [() => !s.hold, 'The agent gets it and carries on']] },
    close: { asks: { ...LATE, photos: 6, login: 40 }, start: 'photos', length: 14, steps: [
      [0, 'An agent is in the middle of a long job'], [3, 'ctrl+b then d closes the window', shut, 'Close the window'], [5, 'The agent carries on without it'],
      ...typed('inout', 7, t => { $('.shell input').value = t; }), [8.6, "Open it again: it's done, and wants a yes", reopen]] },
    find: { asks: LATE, start: 'search', length: 10, steps: [
      [0, 'Find something by typing a bit of it'], [1.5, 'ctrl+alt+p, then type', palette, 'Open the search, then type'],
      ...typed('frost', 3, query), [6, 'enter takes you there', () => pick(0), 'And it takes you there']] },
  };
  const ORDER = ['needs', 'answer', 'close', 'find'];
  let auto = '', once = false, paused = false, steps = [], ends = 0;

  function start(name) {
    const sc = scenes[name];
    auto = name;
    paused = false;
    reset(sc.asks);
    s.open = sc.start;
    steps = [...sc.steps];
    ends = sc.length;
    write(sc.steps[0]);
    buttons();
  }
  function write([, words, , tapped]) {
    if (!words) return;
    caption.textContent = touch.matches && tapped || words;
    if (once) said.textContent = caption.textContent; // you asked to be shown this one
  }
  const isDue = ([at]) => typeof at === 'function' ? at() : at <= s.clock;
  function buttons() {
    play.hidden = false;
    play.textContent = !auto ? 'Play' : paused ? 'Play' : 'Pause';
  }
  // From here the keys are yours. What the agents were doing goes on.
  function takeOver() {
    if (!auto) return;
    auto = '';
    paused = false;
    steps = [];
    once = false;
    caption.textContent = 'Your turn. The agents carry on by themselves.';
    buttons();
    hurry();
    if (s.closed) $('.shell input').value = '';
    if (root.contains(document.activeElement)) typeHere();
  }
  // To the box you type in, if there's one.
  function typeHere() {
    const input = s.closed ? $('.shell input') : s.palette && $('.palette input');
    if (input) input.focus({ preventScroll: true });
  }

  // ---- The clock ----

  const TICK = .1, FRAMES = ['◜', '◝', '◞', '◟'];
  let seen = true;
  function tick() {
    if (document.hidden || paused || (auto && !seen)) return;
    s.clock += TICK;
    for (;;) {
      const i = s.due.findIndex(d => d.at <= s.clock);
      if (i < 0) break;
      s.due.splice(i, 1)[0].fn();
    }
    while (auto && steps.length && isDue(steps[0])) {
      const next = steps.shift();
      if (next[2]) next[2]();
      write(next);
    }
    if (auto && s.clock >= ends) {
      if (once) { takeOver(); once = false; }
      else start(ORDER[(ORDER.indexOf(auto) + 1) % ORDER.length]);
    }
    show();
  }
  function show() {
    draw();
    const f = still.matches ? '◌' : FRAMES[Math.floor(s.clock * 5) % 4];
    for (const el of root.querySelectorAll('.spin')) if (el.textContent !== f) el.textContent = f;
  }

  // ---- Listening ----

  const ACTS = {
    go, back, needs: goToNeeds, palette, reopen, undo, pane: decisions, send: answer, permit: a => permit(a === '1'),
    project: a => go(a === '1' ? 'frost' : 'search'), menu: () => { s.menu = s.menu ? '' : 'click'; }, key: k => { s.menu = ''; MENU[k](); },
    option: a => choose(+a), pick: a => pick(+a),
  };
  root.addEventListener('pointerdown', takeOver);
  root.addEventListener('click', e => {
    takeOver();
    const b = e.target.closest('[data-act]');
    const layer = e.target.closest('.over');
    if (b) ACTS[b.dataset.act](b.dataset.arg);
    else if (!layer) Object.assign(s, { palette: null, menu: '' });
    show();
    typeHere();
    // After a click the keys go on working, whatever became of the button.
    if (!root.contains(document.activeElement) || (e.detail && document.activeElement.tagName !== 'INPUT')) root.focus({ preventScroll: true });
  });
  root.addEventListener('keydown', e => {
    if (e.key === 'Tab' && !s.menu) return;
    if (auto && !['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) takeOver();
    if ((e.key === 'Enter' || e.key === ' ') && e.target.closest('button')) return;
    if (!key(e)) return;
    e.preventDefault();
    const typing = s.palette || s.closed;
    show();
    if (!typing && !(document.activeElement && document.activeElement !== document.body && root.contains(document.activeElement))) root.focus({ preventScroll: true });
  });
  root.addEventListener('input', e => {
    if (s.palette && e.target.closest('.palette')) { query(e.target.value); show(); }
  });
  root.addEventListener('submit', e => {
    e.preventDefault();
    const input = $('.shell input');
    if (input.value.trim() === 'inout') { reopen(); show(); root.focus({ preventScroll: true }); } else input.value = '';
  });
  play.addEventListener('click', () => {
    once = false;
    if (auto) { paused = !paused; buttons(); } else { start(ORDER[0]); show(); }
  });
  for (const b of document.querySelectorAll('[data-scene]')) b.addEventListener('click', () => {
    once = true;
    start(b.dataset.scene);
    show();
    root.focus({ preventScroll: true });
    document.getElementById('try').scrollIntoView();
  });
  new IntersectionObserver(es => { seen = es[es.length - 1].isIntersecting; }, { threshold: .2 }).observe(root);

  const copy = document.getElementById('copy');
  if (navigator.clipboard) {
    copy.hidden = false;
    copy.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(document.getElementById('command').textContent);
        copy.textContent = 'Copied';
      } catch { copy.textContent = "Couldn't copy"; }
      setTimeout(() => { copy.textContent = 'Copy'; }, 2000);
    });
  }

  root.textContent = '';
  if (still.matches) {
    // Nothing moves until you ask: it waits where one agent already needs you.
    reset({ ...LATE, login: .1 });
    caption.textContent = 'One of four agents needs you. ' + (touch.matches ? 'Tap its pop-up.' : 'Press ctrl+shift+g, or click it.');
    buttons();
  } else start(ORDER[0]);
  show();
  setInterval(tick, TICK * 1000);
})();
