// Search: the index is loaded when someone opens it.
{
  const most = 20; // results shown
  // Not of the type search: there Escape empties the field and leaves the dialog open.
  const input = el('input', { type: 'text', id: '_words', className: 'search-box', autocomplete: 'off', spellcheck: false });
  const close = el('button', { type: 'button' }, texts.close);
  const count = el('p', { className: 'count' });
  const list = el('ul', { className: 'pages' });
  const form = el('form', {}, el('label', { htmlFor: '_words' }, texts.search), input, close);
  const dialog = el('dialog', {}, form, count, list);
  dialog.setAttribute('aria-label', texts.search);
  dialog.setAttribute('closedby', 'any'); // a click beside it closes it
  count.setAttribute('role', 'status');
  document.body.append(dialog);

  let rank = null; // the search in the index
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
    if (heading) link.append(': ', ...marked(heading.text, marks));
    return el('li', {}, link, ` ${texts.in} ${page.section} `, el('span', {}, ...marked(snippet(found, words, marks), marks)));
  };

  const search = async () => {
    if (!rank) count.textContent = texts.loading;
    try {
      rank ??= await load();
    } catch {
      count.textContent = texts.failed;
      list.replaceChildren();
      return;
    }
    // Read after the wait, so that the last thing typed counts.
    const words = fold(input.value.normalize('NFC')).split(/\s+/).filter(Boolean);
    const { results, marks } = rank(input.value);
    const said = { 0: texts.none, 1: texts.one }[results.length] ?? texts.many;
    const more = results.length > most ? texts.first : '';
    count.textContent = words.length ? filled(said, { n: results.length }) + filled(more, { n: most }) : '';
    list.replaceChildren(...results.slice(0, most).map((found) => result(found, words, marks)));
  };

  const open = () => {
    // The dialog gives the focus back on closing, so it must not remember an element in the closed menu.
    document.querySelector(':popover-open')?.hidePopover();
    if (!dialog.open) dialog.showModal();
    input.select();
    search();
  };
  // On the document, so that an element another part adds later opens it too.
  document.addEventListener('click', (event) => event.target.closest('[data-search]') && open());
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
    stops[at + step]?.focus();
  });
}
