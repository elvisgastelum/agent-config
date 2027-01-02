// Search: the index is loaded when someone opens it.
{
  const most = 20; // results shown
  // Not of the type search: there Escape empties the field and leaves the dialog open.
  const input = el('input', { type: 'text', id: '_words', className: 'search-box', autocomplete: 'off', spellcheck: false });
  const close = el('button', { type: 'button' }, texts.close);
  const count = el('p', { className: 'count' });
  const hint = el('p', { className: 'hint', hidden: true });
  const status = el('div', {}, count, hint);
  const list = el('div', { className: 'pages' });
  const scroller = el('div', { className: 'found' }, status, list);
  const icon = document.querySelector('[data-search] svg').cloneNode(true);
  const form = el('form', {}, el('label', { htmlFor: '_words', className: 'unseen' }, texts.search), icon, input, close);
  const dialog = el('dialog', {}, form, scroller);
  dialog.setAttribute('aria-label', texts.search);
  dialog.setAttribute('closedby', 'any'); // a click beside it closes it
  status.setAttribute('role', 'status');
  document.body.append(dialog);

  let rank = null; // the search in the index
  let loading = null; // the one load on its way
  let latest = 0; // the number of the last search
  const load = async () => {
    const answer = await fetch(new URL('search.json', site));
    if (!answer.ok) throw new Error(answer.statusText);
    return ranker(await answer.json());
  };

  // marked returns the pieces of text, with the marks marked.
  const marked = (text, marks) => {
    const any = new RegExp(marks.map((w) => w.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&')).join('|'), 'g');
    const pieces = [];
    let end = 0;
    for (const { 0: found, index } of fold(text).matchAll(any)) {
      pieces.push(text.slice(end, index), el('mark', {}, text.slice(index, index + found.length)));
      end = index + found.length;
    }
    return [...pieces, text.slice(end)];
  };

  // around returns the part of text around the first mark, or its start.
  const around = (text, marks) => {
    const folded = fold(text);
    const at = Math.min(...marks.map((w) => folded.indexOf(w)).filter((i) => i >= 0));
    const start = at < 60 || at === Infinity ? 0 : text.indexOf(' ', at - 60) + 1;
    const rest = text.slice(start);
    const shown = rest.length > 160 ? rest.slice(0, 160).replace(/\S*$/, '…') : rest;
    return (start ? '… ' : '') + shown;
  };

  // snippet returns what a result says under its link.
  const snippet = ({ page, heading, text }, words, marks) => {
    if (!heading) {
      const summary = fold(page.summary);
      const found = fold(text);
      if (words.every((w) => summary.includes(w)) || !marks.some((w) => found.includes(w))) return page.summary;
    }
    return around(text, marks);
  };

  const result = (found, words, marks) => {
    const { page, heading } = found;
    const link = el('a', { href: new URL(page.path + (heading ? `#${heading.id}` : ''), site) });
    link.append(...marked(page.title, marks));
    if (heading) {
      const separator = el('span', {}, '›');
      separator.setAttribute('aria-hidden', 'true');
      // The spaces are outside of it, so that they part the two names for a screen reader too.
      link.append(' ', separator, ' ', ...marked(heading.text, marks));
    }
    return el('li', {}, link, el('span', {}, ...marked(snippet(found, words, marks), marks)));
  };

  // grouped returns each section's heading and list of results.
  const grouped = (results, words, marks) => {
    // Groups come in the order of their best result and keep the rank order, so the first link is the best result.
    const groups = new Map();
    for (const found of results) {
      const { section } = found.page;
      if (!groups.has(section)) groups.set(section, []);
      groups.get(section).push(found);
    }
    return [...groups].flatMap(([section, found], n) => {
      const id = `_group-${n}`;
      const items = el('ul', {}, ...found.map((one) => result(one, words, marks)));
      items.setAttribute('aria-labelledby', id);
      return [el('h2', { id }, section), items];
    });
  };

  const advise = (text) => {
    hint.textContent = text;
    hint.hidden = !text;
  };

  const search = async () => {
    const mine = ++latest;
    if (!rank) {
      count.textContent = texts.loading;
      advise('');
    }
    try {
      rank ??= await (loading ??= load());
    } catch {
      loading = null;
      if (mine !== latest) return;
      count.textContent = texts.failed;
      advise('');
      list.replaceChildren();
      return;
    }
    // Only the last search shows results: another one would take the focus from a result.
    if (mine !== latest) return;
    const words = fold(input.value.normalize('NFC')).split(/\s+/).filter(Boolean);
    const { results, marks } = rank(input.value);
    const said = { 0: texts.none, 1: texts.one }[results.length] ?? texts.many;
    const more = results.length > most ? texts.first : '';
    count.textContent = words.length ? filled(said, { n: results.length }) + filled(more, { n: most }) : '';
    advise(words.length ? (results.length ? '' : texts.tip) : texts.hint);
    list.replaceChildren(...grouped(results.slice(0, most), words, marks));
    scroller.scrollTop = 0;
  };

  const open = (opener) => {
    // The dialog gives the focus back on closing, so it must not remember an element in the closed menu.
    document.querySelector(':popover-open')?.hidePopover();
    if (!dialog.open) {
      opener?.focus(); // Safari does not focus a clicked button, and the dialog gives the focus back to what had it
      dialog.showModal();
    }
    input.focus();
    input.select();
    search();
  };
  // On the document, so that an element another part adds later opens it too.
  document.addEventListener('click', (event) => {
    const opener = event.target.closest('[data-search]');
    if (opener) open(opener);
  });
  addEventListener('keydown', (event) => {
    if ((event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      open();
    }
  });
  input.addEventListener('input', search);
  close.addEventListener('click', () => dialog.close());
  list.addEventListener('click', (event) => event.target.closest('a') && dialog.close());
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    list.querySelector('a')?.click();
  });
  dialog.addEventListener('keydown', (event) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    const stops = [input, ...list.querySelectorAll('a')];
    const at = stops.indexOf(document.activeElement);
    if (!step || at < 0) return;
    event.preventDefault();
    const next = stops[at + step];
    next?.focus();
    next?.closest('li')?.scrollIntoView({ block: 'nearest' }); // the whole row, not only its link
  });
}
