// The parts of InOut on its page that you can play with: having something
// built, a decision, how much a session decides, and the themes. All of it is
// drawn here with made-up projects. Nothing runs and nothing leaves the page.
'use strict';
(() => {
  const id = s => document.getElementById(s);
  const esc = s => s.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
  const still = matchMedia('(prefers-reduced-motion: reduce)');
  const tell = s => { id('tell').textContent = s; };
  const g = (kind, word = '') => `<span class="g ${kind}" aria-hidden="true"></span>${word && `<span class="hidden">${word}</span>`}`;
  const title = (left, right = '') => `<p class="title"><span>${left}</span>${right && `<span class="m">${right}</span>`}</p>`;

  // Draws html in el only when it's different, and keeps the focus where it was.
  const drawn = new Map();
  function put(el, html) {
    if (drawn.get(el) === html) return;
    drawn.set(el, html);
    const had = el.contains(document.activeElement) && document.activeElement;
    const key = had && (had.dataset.do || '') + (had.dataset.arg || '');
    const was = el.offsetHeight;
    el.innerHTML = html;
    // When it's above what you're reading, what you're reading stays put.
    if (el.getBoundingClientRect().bottom < innerHeight / 3) scrollBy({ top: el.offsetHeight - was, behavior: 'instant' });
    if (!had) return;
    const again = [...el.querySelectorAll('[data-do]')].find(b => b.dataset.do + (b.dataset.arg || '') === key);
    (again || el).focus({ preventScroll: true });
  }
  const button = (act, arg, body, cls = '', more = '') => `<button type="button" class="${cls}" data-do="${act}" data-arg="${arg}" ${more}>${body}</button>`;
  // Every button in el says what it does and to which one.
  function listen(el, acts) {
    el.tabIndex = -1;
    el.addEventListener('click', e => {
      const b = e.target.closest('[data-do]');
      if (b) { acts[b.dataset.do](b.dataset.arg); drawBuild(); drawBar(); }
    });
  }

  // ---- 1. Having something built ----

  const JOBS = [
    { ask: 'A recipe app that works with no signal', name: 'Recipe app',
      parts: [
        { key: '1A', name: 'Keep recipes on the phone', now: ['Reading how recipes are saved', 'Writing the store', 'Running its tests'] },
        { key: '1B', name: 'The recipe pages', now: ['Drawing the list', 'Building the recipe page', 'Checking it on a small screen'] },
        { key: '2A', name: 'Search by ingredient', after: '1A', now: ['Reading how recipes are kept', 'Writing the search', 'Running every test'] }],
      q: { title: 'What to show when a photo is missing', yes: ['A drawing of the dish', 'A plain space'] },
      posts: { contract: 'Recipes are saved on the phone first and sent on when there\'s signal.', done: 'The store is in, with tests. Search can use it.' } },
    { ask: 'Split the bills with my flatmates', name: 'Flat bills',
      parts: [
        { key: '1A', name: 'Who owes what', now: ['Reading how a bill is stored', 'Writing the sums', 'Testing odd pennies'] },
        { key: '1B', name: 'Adding a bill', now: ['Drawing the form', 'Building the form', 'Trying it by keyboard'] },
        { key: '2A', name: 'Settling up', after: '1A', now: ['Reading how the sums work', 'Building the page', 'Running every test'] }],
      q: { title: 'Who pays the odd penny', yes: ['Whoever added the bill', 'Each flatmate in turn'] },
      posts: { contract: 'Every amount is in whole pennies, never pounds.', done: 'The sums are in, with tests. Settling up can use them.' } },
    { ask: 'Warn me the evening before a frost', name: 'Garden notes',
      parts: [
        { key: '1A', name: 'Read the forecast', now: ['Comparing two forecasts', 'Writing the reader', 'Testing a missing day'] },
        { key: '1B', name: 'The list of plants', now: ['Drawing the list', 'Adding the tender ones', 'Trying it on a phone'] },
        { key: '2A', name: 'The evening warning', after: '1A', now: ['Reading what the forecast gives', 'Writing the warning', 'Running every test'] }],
      q: { title: 'When to send the warning', yes: ['Six in the evening', 'As soon as it\'s forecast'] },
      posts: { contract: 'A frost is two degrees or under, as the forecast is for the air and not the ground.', done: 'The forecast is in, with tests. The warning can use it.' } },
  ];
  const buildEl = id('build');
  let job = JOBS[0], phase = 'pick', clock = 0, due = [], parts = [], posts = [], chosen = '', auto = false, paused = false, inView = true;
  const later = (secs, fn) => due.push({ at: clock + secs, fn });
  const partOf = k => parts.find(p => p.key === k);

  function plan(i) {
    job = JOBS[i];
    phase = 'plan';
    due = [];
    posts = [];
    chosen = '';
    parts = job.parts.map(p => ({ ...p, state: 'soon', line: p.after ? 'Waits for the first part' : 'Ready to start', shown: false }));
    parts.forEach((p, n) => later(still.matches ? 0 : .9 + n * .5, () => { p.shown = true; }));
    later(still.matches ? 0 : 2.6, () => { phase = 'ready'; tell(`The main agent split it in three: ${job.parts.map(p => p.name).join(', ')}. Nothing starts until you say go.`); });
  }
  function work(p, secs, then) {
    p.state = 'works';
    p.line = p.now[0];
    later(secs * .35, () => { if (p.state === 'works') p.line = p.now[1]; });
    later(secs * .75, () => { if (p.state === 'works') p.line = p.now[2]; });
    later(secs, then);
  }
  const post = (by, kind, text) => posts.push({ by, kind, text });
  function finish(p) {
    p.state = 'done';
    p.line = 'Done';
    if (parts.every(q => q.state === 'done')) later(.8, () => {
      phase = 'done';
      post('Main agent', 'status', 'All three parts are done and the tests pass. Nothing has been pushed. Tell me when you want it to be.');
      tell(job.name + ' is finished.');
    });
  }
  function go() {
    if (phase !== 'ready') return;
    phase = 'runs';
    tell('The sessions are starting.');
    const [a, b, c] = parts;
    later(.4, () => work(a, 9, () => {
      finish(a);
      post(a.name, 'status', job.posts.done);
      later(1, () => work(c, 8, () => finish(c)));
    }));
    later(1, () => work(b, 5.5, () => {
      b.state = 'decides';
      b.line = 'Has a question for you';
      auto = false;
      tell(`${b.name} needs you: ${job.q.title}`);
    }));
    later(4, () => post(a.name, 'decision', job.posts.contract));
  }
  function choose(i) {
    const b = partOf('1B');
    if (b.state !== 'decides') return;
    chosen = job.q.yes[i];
    post(b.name, 'decision', `${job.q.title}: ${chosen.charAt(0).toLowerCase() + chosen.slice(1)}.`);
    b.now = [b.now[1], b.now[2], b.now[2]];
    work(b, 4, () => finish(b));
    tell(b.name + ' has your answer and carries on.');
  }
  function drawBuild() {
    const asks = parts.find(p => p.state === 'decides'), busy = parts.filter(p => p.state === 'works').length;
    buildEl.classList.toggle('calls', !!asks);
    let out = title("What do you want built?") + `<div class="jobs">${JOBS.map((j, i) => button('plan', i, esc(j.ask), '', `aria-pressed="${phase !== 'pick' && j === job}"`)).join('')}</div>`;
    if (phase !== 'pick') {
      const shown = parts.filter(p => p.shown);
      out += `<div class="project"><p class="head"><b>${job.name}</b><span>${phase === 'plan' ? g('works') + ' planning' : phase === 'ready' ? 'the plan' : phase === 'done' ? g('done') + ' finished' : (busy ? `${g('works')} ${busy} working ` : '') + (asks ? `<span class="n">${g('decides')} 1 asks</span>` : '')}</span></p><div>` +
        `<h3>${phase === 'plan' || phase === 'ready' ? 'HOW IT WOULD SPLIT IT' : 'SESSIONS'}</h3><ul class="parts">` +
        shown.map(p => `<li class="${p.state}"><b>${p.name}</b>${g(p.state, { soon: 'not started', works: 'working', decides: 'needs you', done: 'finished' }[p.state])}<span class="what">${esc(p.line)}</span></li>`).join('') + '</ul>' + (asks ? `<div class="asked"><p>${g('decides')} <b>${job.q.title}?</b></p><div class="two">${job.q.yes.map((y, i) => button('choose', i, `<b>${i + 1}</b> ${y}${i ? '' : ' <span class="d">Suggested</span>'}`)).join('')}</div></div>` : '') + '</div>';
      if (phase !== 'plan' && phase !== 'ready') out += `<div><h3>FORUM</h3><ul class="posts">` + (posts.length ? posts.map(p => `<li><span class="by">${p.by}</span> <span class="m">${p.kind}</span><br>${esc(p.text)}</li>`).join('') : '<li class="m">The sessions post here as they go.</li>') + '</ul></div>';
      if (phase === 'ready') out += `<div class="ready">${button('go', '', 'Go ahead', 'go')}<span class="m">In InOut you can ask for changes first.</span></div>`;
      out += '</div>';
    }
    if (auto) out += `<div class="foot">${button('pause', '', paused ? 'Play the demo' : 'Pause the demo')}</div>`;
    put(buildEl, out);
  }
  listen(buildEl, {
    plan: i => { auto = false; paused = false; plan(+i); drawBuild(); const head = buildEl.querySelector('.head'); if (head.getBoundingClientRect().top > innerHeight * .55) head.scrollIntoView({ block: 'start' }); },
    go: () => { auto = false; paused = false; go(); }, choose: i => { auto = false; choose(+i); }, pause: () => { paused = !paused; },
  });

  // ---- 2. A decision ----

  const CARDS = [
    { short: 'Order of results', who: 'Search by ingredient', title: 'Which recipes should come first in a search',
      facts: [['CHECKED', 'Read src/search.ts: recipes come back in the order they were added.'], ['EXAMPLE', 'Someone has eggs and spinach. An omelette needs nothing else, and a lasagne needs six more things.'], ['IF NOTHING', 'The oldest recipe comes first, even when it needs the most shopping.']],
      options: [
        { name: 'Fewest things to buy first', does: "I sort by what's missing, so the omelette is first.", plus: 'You can cook it now', why: 'Why: people search by ingredient to use up what they have.', then: ['● Good, then the omelette comes before the lasagne.', '● Edit(src/search.ts)', '    + return byFewestToBuy(recipes, fridge)'] },
        { name: 'Highest rated first', does: 'I sort by stars, so the lasagne is first.', plus: 'The best recipes are at the top', why: 'Not picked: it may need a trip to the shop.', then: ['● Good, then the lasagne comes before the omelette.', '● Edit(src/search.ts)', '    + return byStars(recipes)'] }], pick: 0 },
    { short: 'Old photos', who: 'Photo upload', title: 'Whether to delete the full-size photos', hard: true,
      facts: [['CHECKED', 'Counted them: 2,400 photos, each with a small copy. No page uses the big ones.'], ['EXAMPLE', 'Someone zooms in on a cake. They see the small copy, a little soft at the edges.'], ['IF NOTHING', 'The big ones stay, and cost the same to keep as they do today.']],
      options: [
        { name: 'Keep them', does: 'I leave them where they are and note it in the README.', plus: 'You can change your mind', why: "Why: deleting them can't be undone, and nothing needs the room.", then: ['● Kept. I\'ve noted in the README where they are.', '● Edit(README.md)'] },
        { name: 'Delete them', does: 'I delete the full-size photos and keep the small copies.', plus: 'Less to store', why: "Not picked: they can't be brought back.", then: ['● Deleting the full-size photos. The small copies stay.', '● Bash(npm run photos:clean)'] }], pick: 0 },
  ];
  const decideEl = id('decide');
  let all = false, card = 0, option = CARDS[0].pick, held = 0, state = 'open', lines = [];
  function open(n) {
    card = n;
    all = false;
    state = 'open';
    // InOut picks nothing for you when it's hard to undo.
    option = CARDS[n].hard ? -1 : CARDS[n].pick;
    drawDecide();
  }
  function send() {
    if (option < 0) return;
    state = 'held';
    held = 5;
    tell('Sending your answer in 5 seconds. You can undo it.');
    drawDecide();
  }
  function sent() {
    state = 'sent';
    const o = CARDS[card].options[option];
    lines = ['> You answered: ' + o.name];
    tell(`${CARDS[card].who} has your answer and carries on.`);
    o.then.forEach((l, i) => setTimeout(() => { if (state === 'sent') { lines.push(l); drawDecide(); } }, still.matches ? 0 : 700 * (i + 1)));
  }
  function drawDecide() {
    const c = CARDS[card];
    decideEl.classList.toggle('calls', state === 'open');
    if (state === 'open') put(decideEl, title('Decisions · 1 waiting') +
      `<p>${g('decides')} <span class="n">${c.short}</span> <span class="m">from ${c.who}${c.hard ? ' · hard to undo' : ''}</span></p><p class="big">${c.title}</p>` +
      `<dl class="facts${all ? ' all' : ''}">${c.facts.map(([k, v]) => `<div class="${k === 'EXAMPLE' ? '' : 'rest'}"><dt>${k.charAt(0) + k.slice(1).toLowerCase()}</dt><dd>${esc(v)}</dd></div>`).join('')}</dl>${all ? '' : button('all', '', 'What it checked', 'fold')}<div class="options">` +
      c.options.map((o, i) => button('option', i, `<span>${i + 1}</span><span class="label">${o.name}${i === c.pick ? ' <span class="d">Suggested</span>' : ''}</span><span class="more"><span>${esc(o.does)}</span><span class="extra"><span class="d">+</span> ${o.plus}</span><span class="m extra">${esc(o.why)}</span></span>`, '', `aria-pressed="${i === option}"`)).join('') +
      `</div><div class="acts">${option < 0 ? '<span class="m">Pick one first. This can\'t be undone later.</span>' : button('send', '', 'Send answer', 'go')}</div>`);
    else if (state === 'held') put(decideEl, title('Decisions') + `<div class="hold"><p class="big">${c.title}</p><p>You: <b>${c.options[option].name}</b></p>` +
      (still.matches ? '' : `<div class="track"><i style="transform:scaleX(${(held / 5).toFixed(3)})"></i></div>`) +
      `<div class="acts">${button('undo', '', 'Undo')}<span class="m">sending in ${Math.ceil(held)}s</span></div></div>`);
    else put(decideEl, title(c.who, g('works') + ' working') + `<div class="talk">${lines.map(l => `<div class="new">${esc(l)}</div>`).join('')}</div>` +
      (lines.length > c.options[option].then.length ? `<div class="acts">${button('open', 1 - card, card ? 'Back to the first one' : "Try one that's hard to undo")}</div>` : ''));
  }
  listen(decideEl, { all: () => { all = true; drawDecide(); }, option: i => { option = +i; drawDecide(); }, send, undo: () => { state = 'open'; held = 0; tell('Undone. It waits for you again.'); drawDecide(); }, open: n => open(+n) });

  // ---- 3. How much a session decides, and how it tells you ----

  // The words and the rule are InOut's: internal/app/decides.go, threshold.go.
  const STEPS = [
    ['Nothing', 'It asks you everything, even which folder a new file goes in.'],
    ['The easy ones', "It settles what's easy to undo, such as a file's name. It asks about what changes the outcome, such as what a page shows."],
    ["All but what's hard to undo", "It also settles what changes the outcome, such as what a page shows. It asks about what's hard to undo, such as deleting old data."],
    ['Everything it can', 'It settles anything that stays on this computer. It still asks before anything leaves it: a push, a pull request, a deploy or a message to somebody.'],
  ];
  // Each with the step from which a session settles it by itself: 5 is never.
  const SAMPLES = [["What to call the new file", 2], ['Which folder the tests go in', 2], ['What an expired sign-in shows', 3], ['Which recipes come first', 3], ['Deleting the old photos', 4], ['Pushing to GitHub', 5], ['Messaging the team', 5]];
  const slideEl = id('slide');
  slideEl.innerHTML = title('What it decides without you') + `<label class="hidden" for="range">What it decides without you</label><input id="range" type="range" min="1" max="4" step="1" value="2"><div class="stops" aria-hidden="true"><i></i><i></i><i></i><i></i></div><div class="ends" aria-hidden="true"><span>Nothing</span><span>Everything it can</span></div><p class="step"></p><ul class="sift">${SAMPLES.map(([t]) => `<li><span></span><span>${t}</span><span class="who"></span></li>`).join('')}</ul>`;
  const range = id('range');
  function drawSlide() {
    const at = +range.value, [name, what] = STEPS[at - 1];
    range.setAttribute('aria-valuetext', name);
    slideEl.querySelector('.step').innerHTML = `<b>${name}</b>${what}`;
    slideEl.querySelectorAll('.sift li').forEach((li, i) => {
      const takes = at >= SAMPLES[i][1];
      li.className = takes ? 'takes' : 'you';
      li.firstChild.innerHTML = g(takes ? 'call' : 'asks');
      li.lastChild.innerHTML = takes ? '<span class="d">settles it</span>' : '<span class="n">asks you</span>';
    });
  }
  range.addEventListener('input', () => {
    drawSlide();
    const n = SAMPLES.filter(x => +range.value < x[1]).length;
    tell(`${n} of these ${SAMPLES.length} would reach you.`);
  });

  const TELLS = [
    ['Notification', 'Its row turns purple and a message shows for a few seconds, as for anything that needs you.'],
    ['Card that stays', 'A card stays at the top left until you answer or dismiss it. It never takes the keyboard.'],
    ['Popup box', "A box asks you to go to it. It waits until you've stopped typing, and shows as a card until then."],
  ];
  const stuckEl = id('stuck');
  let how = 1;
  stuckEl.innerHTML = title("When it's stuck on you") + `<fieldset class="seg"><legend class="hidden">When it's stuck on you</legend>${TELLS.map(([n], i) => `<label><input type="radio" name="stuck" value="${i}"${i === how ? ' checked' : ''}>${n}</label>`).join('')}</fieldset><p class="says"></p><div class="screen" aria-hidden="true"></div>`;
  function drawStuck() {
    stuckEl.querySelector('.says').textContent = TELLS[how][1];
    const what = '<b class="n">' + g('decides') + ' Egg timer</b>', why = '<br>Which colour the bell should be';
    stuckEl.querySelector('.screen').innerHTML = ['Photo upload', 'Egg timer', 'Login page', 'Weekly planner', 'Frost warnings', 'Shopping list'].map((n, i) =>
      `<div class="row${i === 1 ? ' waits' : ''}">${g(i === 1 ? 'decides' : i === 4 ? 'done' : 'works')} ${n}</div>`).join('') +
      [`<div class="pop corner">${what} <span class="n">needs you</span></div>`, `<div class="pop card">${what}${why}</div>`, `<div class="pop box">${what}${why}<br><span class="m"><kbd>g</kbd> go to the session<br><kbd>x</kbd> dismiss it</span></div>`][how];
  }
  stuckEl.addEventListener('change', e => { how = +e.target.value; drawStuck(); });

  // ---- 4. Themes ----

  const VARS = { background: 'background', text: 'text', muted: 'muted', accent: 'accent', needs: 'needsYou', working: 'working', done: 'done', error: 'error', surface: 'surface', raised: 'raised', border: 'border', selected: 'selected', button: 'button', cap: 'key_cap' };
  const dark = matchMedia('(prefers-color-scheme: dark)'), picker = id('picker');
  let picked = false;
  function wear(t) {
    for (const [v, name] of Object.entries(VARS)) document.documentElement.style.setProperty('--' + v, t.colours[name]);
    document.documentElement.style.colorScheme = t.light ? 'light' : 'dark';
  }
  const first = () => window.THEMES.find(t => t.id === (dark.matches ? 'dark' : 'light'));
  const order = [...window.THEMES].sort((a, b) => (a.light - b.light) * (dark.matches ? 1 : -1));
  id('worn').innerHTML = title('Garden notes') + `<ul class="parts"><li class="works"><b>Read the forecast</b>${g('works')}<span class="what">Testing a missing day</span></li><li class="decides"><b>The evening warning</b>${g('decides')}<span class="what">Has a question for you</span></li><li class="done"><b>The list of plants</b>${g('done')}<span class="what">Done, with tests</span></li></ul>`;
  picker.setAttribute('role', 'radiogroup');
  picker.setAttribute('aria-label', 'Theme');
  picker.innerHTML = order.map(t => {
    const c = t.colours, bar = (colour, w) => `<i style="background:${colour};width:${w}%"></i>`;
    return `<label class="swatch" style="--bg:${c.background};--t:${c.text};--a:${c.accent};--b:${c.border}"><input type="radio" name="theme" value="${t.id}"><span class="lines" aria-hidden="true">${bar(c.accent, 62)}${bar(c.working, 84)}${bar(c.needsYou, 46)}${bar(c.done, 70)}</span><span class="name">${t.name}</span></label>`;
  }).join('');
  const mark = () => { picker.querySelector(`[value=${first().id}]`).checked = true; };
  picker.addEventListener('change', e => { picked = true; const t = window.THEMES.find(t => t.id === e.target.value); wear(t); e.target.closest('.swatch').scrollIntoView({ block: 'nearest', inline: 'nearest' }); tell(`The page is in ${t.name}.`); });
  dark.addEventListener('change', () => { if (!picked) { wear(first()); mark(); } });
  mark();

  // ---- 5. Making it yours ----

  // Names, choices and words from internal/settings/list.go, and the colours
  // from internal/app/placekeys.go.
  const COLOURS = [['blue', '#7dcfff'], ['pink', '#ff7eb6'], ['sand', '#d8c4a0'], ['orange', '#e8955a'], ['teal', '#73daca'], ['red', '#f7768e'], ['mint', '#b4f9f8'], ['lilac', '#c0caf5']];
  const mine = { colour: 4, list: 0, key: 0, tokens: 1 }, yoursEl = id('yours');
  const KEYS = ['ctrl+shift+g', 'ctrl+shift+u', 'alt+j'];
  const choice = (act, names) => `<div class="choice">${names.map((n, i) => button(act, i, n, '', `aria-pressed="${mine[act] === i}"`)).join('')}</div>`;
  const ROWS = [
    ['Project colour', () => COLOURS[mine.colour][0], () => `<div class="choice dots">${COLOURS.map(([n, c], i) => button('colour', i, `<i style="background:${c}"></i><span class="hidden">${n}</span>`, '', `aria-pressed="${mine.colour === i}"`)).join('')}</div><p class="say-it"><i class="spot" style="background:${COLOURS[mine.colour][1]}"></i> <b>Recipe app</b></p>`],
    ['Shortcuts', () => KEYS[mine.key], () => `<p>Go to what needs you</p>${choice('key', KEYS)}<p class="m">In InOut you press the keys you want. Everything it does has a row, and so does everything a plugin adds.</p>`],
    ['Projects list', () => ['wide', 'narrow strip'][mine.list], () => `${choice('list', ['wide', 'narrow strip'])}<div class="mini ${mine.list ? 'strip' : ''}" aria-hidden="true"><span><i class="spot" style="background:${COLOURS[mine.colour][1]}"></i><b> Recipe app</b><br><i class="spot" style="background:${COLOURS[1][1]}"></i><b> Garden notes</b></span><span>Sessions</span><span>&gt; your session</span></div>`],
    ['Roles', () => 'nine built in', () => `<p><b>Planner</b> splits the work and briefs the sessions. <b>Builder</b> builds one piece of it. <b>Reviewer</b> reads a change and reports. <b>Writer</b> drafts in your voice.</p><p class="m">Each is a text file you can edit, and can have its own model. Add your own.</p>`],
    ["InOut's token use", () => ['low', 'high'][mine.tokens], () => `${choice('tokens', ['low', 'high'])}<p>${mine.tokens ? 'InOut writes summaries of your sessions, checks their questions before you see them, and can suggest improvements each week.' : "No summaries or weekly suggestions. Sessions don't settle anything by themselves, so every question waits for you."}</p><p class="m">What your own sessions use doesn't change, and that's usually far more.</p>`],
  ];
  let openRow = 0;
  function drawYours() {
    put(yoursEl, title('Settings') + ROWS.map(([n, v, body], i) => `<div class="setting">${button('row', i, `<span>${n}</span><span class="m">${v()}</span>`, '', `aria-expanded="${i === openRow}"`)}${i === openRow ? `<div class="inside">${body()}</div>` : ''}</div>`).join(''));
  }
  const set = name => i => { mine[name] = +i; drawYours(); };
  listen(yoursEl, { row: i => { openRow = openRow === +i ? -1 : +i; drawYours(); }, colour: set('colour'), key: set('key'), list: set('list'), tokens: set('tokens') });
  drawYours();

  // ---- The bar along the bottom ----

  const bar = id('bar'), barGo = id('bar-go');
  const seen = new Map();
  const watcher = new IntersectionObserver(es => { for (const e of es) seen.set(e.target, e.isIntersecting); inView = seen.get(buildEl) !== false; drawBar(); }, { threshold: .15 });
  function drawBar() {
    const busy = parts.filter(p => p.state === 'works').length, asks = parts.some(p => p.state === 'decides');
    bar.hidden = !(busy || asks) || !!seen.get(buildEl);
    if (bar.hidden) return;
    put(id('bar-left'), `<b>${job.name}</b> ${busy ? `${g('works')} ${busy} working` : ''}`);
    put(barGo, asks ? 'Needs you' : 'Go to it');
    barGo.className = asks ? 'n' : '';
  }
  barGo.addEventListener('click', () => { buildEl.querySelector('.head').scrollIntoView({ block: 'start' }); buildEl.focus({ preventScroll: true }); });

  // ---- The clock ----

  const TICK = .1;
  setInterval(() => {
    if (document.hidden) return;
    if (state === 'held') {
      held -= TICK;
      if (held <= 0) sent();
      drawDecide();
    }
    if (paused || (auto && !inView) || phase === 'pick') return;
    clock += TICK;
    for (let i; (i = due.findIndex(d => d.at <= clock)) >= 0;) due.splice(i, 1)[0].fn();
    if (auto && phase === 'ready' && !due.length) later(2.2, () => { if (auto) go(); });
    drawBuild();
    drawBar();
  }, TICK * 1000);

  const copy = id('copy');
  if (navigator.clipboard) {
    copy.hidden = false;
    copy.addEventListener('click', async () => {
      try { await navigator.clipboard.writeText(id('command').textContent); copy.textContent = 'Copied'; } catch { copy.textContent = "Couldn't copy"; }
      setTimeout(() => { copy.textContent = 'Copy'; }, 2000);
    });
  }

  drawBuild();
  drawDecide();
  drawSlide();
  drawStuck();
  watcher.observe(buildEl);
  // It plays by itself once, as far as the question, and then waits for you.
  if (!still.matches) setTimeout(() => { if (phase === 'pick') { auto = true; plan(0); } }, 1400);
})();
