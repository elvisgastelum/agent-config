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

  let index = null;
  const load = async () => {
    const answer = await fetch(new URL('search.json', site));
    if (!answer.ok) throw new Error(answer.statusText);
    return answer.json();
  };

  // worth says how well a page fits all the words; 0 is not at all.
  const worth = (page, words) => {
    const title = fold(page.title);
    const headings = fold(page.headings.map((h) => h.text).join('\n'));
    let total = title === words.join(' ') ? 100 : 0;
    for (const word of words) {
      const points =
        (` ${title}`.includes(` ${word}`) && 50) ||
        (title.includes(word) && 30) ||
        (headings.includes(word) && 15) ||
        (fold(page.summary).includes(word) && 10) ||
        (fold(page.text).includes(word) && 2);
      if (!points) return 0;
      total += points;
    }
    return total;
  };

  // marked returns the pieces of text, with the words marked.
  const marked = (text, words) => {
    const any = new RegExp(words.map((w) => w.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&')).join('|'), 'g');
    const pieces = [];
    let end = 0;
    for (const { 0: found, index } of fold(text).matchAll(any)) {
      pieces.push(text.slice(end, index), el('mark', {}, text.slice(index, index + found.length)));
      end = index + found.length;
    }
    return [...pieces, text.slice(end)];
  };

  // around returns the part of the text of page with one of the words, or the summary.
  const around = (page, words) => {
    const text = fold(page.text);
    const at = Math.min(...words.map((w) => text.indexOf(w)).filter((i) => i >= 0));
    if (at === Infinity || words.every((w) => fold(page.summary).includes(w))) return page.summary;
    const start = at < 60 ? 0 : page.text.indexOf(' ', at - 60) + 1;
    const rest = page.text.slice(start);
    const shown = rest.length > 160 ? rest.slice(0, 160).replace(/\S*$/, '…') : rest;
    return (start ? '… ' : '') + shown;
  };

  const result = (page, words) => {
    const inTitle = words.every((w) => fold(page.title).includes(w));
    const heading = !inTitle && page.headings.find((h) => words.every((w) => fold(h.text).includes(w)));
    const link = el('a', { href: new URL(page.path + (heading ? `#${heading.id}` : ''), site) });
    link.append(...marked(page.title, words));
    if (heading) link.append(': ', ...marked(heading.text, words));
    return el('li', {}, link, ` ${texts.in} ${page.section} `, el('span', {}, ...marked(heading ? page.summary : around(page, words), words)));
  };

  const search = async () => {
    if (!index) count.textContent = texts.loading;
    try {
      index ??= await load();
    } catch {
      count.textContent = texts.failed;
      list.replaceChildren();
      return;
    }
    // Read after the wait, so that the last thing typed counts.
    const words = fold(input.value.normalize()).split(/\s+/).filter(Boolean);
    const found = index.map((page) => ({ page, points: words.length && worth(page, words) }))
      .filter(({ points }) => points)
      .sort((a, b) => b.points - a.points);
    const said = { 0: texts.none, 1: texts.one }[found.length] ?? texts.many;
    const more = found.length > most ? texts.first : '';
    count.textContent = words.length ? filled(said, { n: found.length }) + filled(more, { n: most }) : '';
    list.replaceChildren(...found.slice(0, most).map(({ page }) => result(page, words)));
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
