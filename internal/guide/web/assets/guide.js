// Search, copy buttons and questions. The page works without them. Every text goes in as text: the
// content security policy refuses HTML from a script.
'use strict';

const site = new URL('.', document.currentScript.src);

// el makes an element. A string among the children becomes text.
const el = (name, properties = {}, ...children) => {
  const node = Object.assign(document.createElement(name), properties);
  node.append(...children);
  return node;
};

// Search: the index is loaded when someone opens it.
{
  const most = 20; // results shown
  // Not of the type search: there Escape empties the field and leaves the dialog open.
  const input = el('input', { type: 'text', id: '_words', autocomplete: 'off', spellcheck: false });
  const close = el('button', { type: 'button' }, 'Close');
  const count = el('p', { className: 'count' });
  const list = el('ul', { className: 'pages' });
  const form = el('form', {}, el('label', { htmlFor: '_words' }, 'Search the guide'), input, close);
  const dialog = el('dialog', {}, form, count, list);
  dialog.setAttribute('aria-label', 'Search the guide');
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
    const title = page.title.toLowerCase();
    const headings = page.headings.map((h) => h.text).join('\n').toLowerCase();
    let total = title === words.join(' ') ? 100 : 0;
    for (const word of words) {
      const points =
        (` ${title}`.includes(` ${word}`) && 50) ||
        (title.includes(word) && 30) ||
        (headings.includes(word) && 15) ||
        (page.summary.toLowerCase().includes(word) && 10) ||
        (page.text.toLowerCase().includes(word) && 2);
      if (!points) return 0;
      total += points;
    }
    return total;
  };

  // marked returns the pieces of text, with the words marked.
  const marked = (text, words) => {
    const any = new RegExp(`(${words.map((w) => w.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&')).join('|')})`, 'i');
    return text.split(any).map((piece, i) => (i % 2 ? el('mark', {}, piece) : piece));
  };

  // around returns the part of the text of page with one of the words, or the summary.
  const around = (page, words) => {
    const text = page.text.toLowerCase();
    const at = Math.min(...words.map((w) => text.indexOf(w)).filter((i) => i >= 0));
    if (at === Infinity || words.every((w) => page.summary.toLowerCase().includes(w))) return page.summary;
    const start = at < 60 ? 0 : page.text.indexOf(' ', at - 60) + 1;
    const rest = page.text.slice(start);
    const shown = rest.length > 160 ? rest.slice(0, 160).replace(/\S*$/, '…') : rest;
    return (start ? '… ' : '') + shown;
  };

  const result = (page, words) => {
    const inTitle = words.every((w) => page.title.toLowerCase().includes(w));
    const heading = !inTitle && page.headings.find((h) => words.every((w) => h.text.toLowerCase().includes(w)));
    const link = el('a', { href: new URL(page.path + (heading ? `#${heading.id}` : ''), site) });
    link.append(...marked(page.title, words));
    if (heading) link.append(': ', ...marked(heading.text, words));
    return el('li', {}, link, ` in ${page.section} `, el('span', {}, ...marked(heading ? page.summary : around(page, words), words)));
  };

  const search = async () => {
    if (!index) count.textContent = 'Loading …';
    try {
      index ??= await load();
    } catch {
      count.textContent = 'The search did not load. Type again to try once more.';
      list.replaceChildren();
      return;
    }
    // Read after the wait, so that the last thing typed counts.
    const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
    const found = index.map((page) => ({ page, points: words.length && worth(page, words) }))
      .filter(({ points }) => points)
      .sort((a, b) => b.points - a.points);
    const more = found.length > most ? `, the first ${most} shown` : '';
    count.textContent = words.length ? `${found.length || 'No'} ${found.length === 1 ? 'page' : 'pages'} found${more}` : '';
    list.replaceChildren(...found.slice(0, most).map(({ page }) => result(page, words)));
  };

  const open = () => {
    if (!dialog.open) dialog.showModal();
    input.select();
    search();
  };
  document.querySelector('#_search').addEventListener('click', open);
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

// Copy buttons. The clipboard exists only on https and on this computer.
if (navigator.clipboard) {
  const shell = /^language-(sh|bash|zsh|shell|console|powershell)$/;
  const piece = /(?:[^'"\\]|\\(?:.|$)|'[^']*'|"(?:[^"\\`$]|\$(?!\()|\\.)*")/.source; // a character or a quoted text
  // A double-quoted text that runs a command or holds a backtick can nest quotes: its block is copied whole.
  // A comment starts at the start of a line or after a blank, outside quotes.
  const comment = new RegExp(`^(${piece}*?)(?:^|\\s+)#.*$`);
  const other = /<<|<#|\$'|\$\{[^}]*[\s"]/; // forms with quotes or # rules of their own: copied whole
  const closed = new RegExp(`^${piece}*$`); // a line that leaves no quote open

  // commands is the text of a block without shell comments: zsh takes a pasted comment for a command.
  const commands = (code) => {
    const text = code.textContent.trimEnd();
    const lines = text.split('\n').map((line) => line.replace(comment, '$1'));
    // After << or an open quote the next lines are a text, where # is no comment.
    if (!shell.test(code.className) || other.test(text) || !lines.every((line) => closed.test(line))) return text;
    return lines.filter((line) => line.trim()).join('\n');
  };

  const said = el('p', { className: 'unseen' });
  said.setAttribute('role', 'status');
  document.body.append(said);
  let reset = () => {}; // takes back what the last copy said
  for (const code of document.querySelectorAll('pre > code:not(.language-output)')) {
    if (!commands(code)) continue;
    const button = el('button', { type: 'button' }, 'Copy');
    const box = el('div', { className: 'code' });
    code.parentNode.replaceWith(box);
    box.append(code.parentNode, button);
    button.addEventListener('click', async () => {
      reset(); // first, so that a screen reader also says the second "Copied"
      let text = 'Copied';
      try {
        await navigator.clipboard.writeText(commands(code));
      } catch {
        text = 'Not copied';
      }
      reset(); // of a button pressed during the wait
      button.textContent = text;
      said.textContent = text;
      const timer = setTimeout(() => reset(), 2000);
      reset = () => {
        clearTimeout(timer);
        button.textContent = 'Copy';
        said.textContent = '';
      };
    });
  }
}

// Questions. The answers stay in this browser, under the page and the key of the question.
const quiz = document.querySelector('.quiz');
if (quiz) {
  const forms = [...quiz.querySelectorAll('form')];
  const score = quiz.querySelector('.score span');
  const keyOf = (form) => `agi-guide:${quiz.dataset.page}:${form.dataset.key}`;
  const inputsOf = (form) => [...form.querySelectorAll('input')];

  // show says whether the answer of the input is right, or nothing without one.
  const show = (form, input) => {
    const result = form.querySelector('.result');
    result.replaceChildren();
    delete form.dataset.result;
    if (input) {
      const right = 'correct' in input.dataset;
      const why = form.querySelectorAll('.why')[inputsOf(form).indexOf(input)].cloneNode(true);
      form.dataset.result = right ? 'right' : 'wrong';
      result.append(el('strong', {}, right ? 'Right.' : 'Wrong.'), ' ', why, right ? '' : ' Pick another answer to try again.');
    }
    score.textContent = `${forms.filter((f) => f.dataset.result === 'right').length} of ${forms.length} right`;
  };

  for (const form of forms) {
    const input = inputsOf(form).find((_, i) => String(i) === saved.get(keyOf(form)));
    if (input) input.checked = true;
    show(form, input);
    form.addEventListener('change', () => show(form));
    form.addEventListener('submit', (event) => {
      event.preventDefault();
      const chosen = form.querySelector('input:checked');
      saved.set(keyOf(form), inputsOf(form).indexOf(chosen));
      show(form, chosen);
    });
  }
  // Only now, so that a screen reader does not read out the saved answers.
  for (const node of [...quiz.querySelectorAll('.result'), score]) node.setAttribute('role', 'status');

  quiz.querySelector('.score button').addEventListener('click', () => {
    for (const form of forms) {
      form.reset();
      saved.set(keyOf(form), null);
      show(form);
    }
    quiz.querySelector('input').focus();
  });
}
