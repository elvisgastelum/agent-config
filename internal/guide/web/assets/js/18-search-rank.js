// The ranking of the search: which pages and headings of the index fit a query, best first.
const ranker = (() => {
  const split = (text) => text.split(/[^\p{L}\p{N}]+/u).filter(Boolean);
  const letter = /[\p{L}\p{N}]/u;

  // field is a text of an entry, ready to search in.
  const field = (weight, text) => {
    const folded = fold(text);
    return { weight, text: folded, words: new Set(split(folded)) };
  };

  // fit says how well word fits the field: whole word, start of a word, inside a word, or not at all.
  const fit = (word, { text, words }) => {
    if (words.has(word)) return 1;
    let best = 0;
    for (let at = text.indexOf(word); at >= 0; at = text.indexOf(word, at + 1)) {
      if (letter.test(text[at - 1] ?? '')) best = Math.max(best, 0.5);
      else if (letter.test(text[at + word.length] ?? '')) best = 0.8;
      else return 1;
    }
    return best;
  };

  // edit tells whether typed is one edit from word: null if not. For an extra or a different letter it
  // gives its place in typed, and else -1.
  const edit = (typed, word) => {
    let at = 0;
    while (at < typed.length && typed[at] === word[at]) at++;
    const same = (a, b) => typed.slice(a) === word.slice(b);
    if (typed.length === word.length) {
      if (at === typed.length) return null;
      if (same(at + 1, at + 1)) return at;
      return typed[at] === word[at + 1] && typed[at + 1] === word[at] && same(at + 2, at + 2) ? -1 : null;
    }
    if (typed.length === word.length + 1) return same(at + 1, at) ? at : null;
    if (typed.length + 1 === word.length) return same(at, at + 1) ? -1 : null;
    return null;
  };

  // close says how near typed is to word: one edit from all of it, or from its start.
  const close = (typed, word) => {
    if (word.length < typed.length - 1) return 0;
    if (edit(typed, word) !== null) return 0.4;
    for (let length = typed.length - 1; length <= typed.length + 1 && length < word.length; length++) {
      const at = edit(typed, word.slice(0, length));
      // A wrong last letter would leave too little: it would match any start one letter shorter.
      if (at !== null && at < typed.length - 1) return 0.3;
    }
    return 0;
  };

  // best is the most points a word gets in one of the fields.
  const best = ({ word, near }, fields) => Math.max(0, ...fields.map((f) => {
    let how = fit(word, f);
    if (!how && near.size) {
      for (const other of f.words) how = Math.max(how, near.get(other) ?? 0);
    }
    return f.weight * how;
  }));

  // sum is the points of all words in the fields; 0 when one of them fits none.
  const sum = (words, fields) => {
    let total = 0;
    for (const word of words) {
      const points = best(word, fields);
      if (!points) return 0;
      total += points;
    }
    return total;
  };

  const prepare = (page) => {
    const title = field(50, page.title);
    const summary = field(10, page.summary);
    const context = { ...title, weight: 10 };
    const headings = page.headings.map((heading) => {
      const name = field(40, heading.text);
      const body = field(3, heading.body);
      return { heading, name, own: [name, body], fields: [name, body, context] };
    });
    const intro = field(3, page.text);
    return {
      page,
      title,
      headings,
      fields: [title, summary, intro],
      across: [title, summary, intro, ...headings.flatMap((h) => [{ ...h.name, weight: 15 }, h.own[1]])],
      rest: [page.text, ...page.headings.map((h) => h.body)].filter(Boolean).join(' '),
    };
  };

  // entries returns the results of one page for the words.
  const entries = ({ page, title, headings, fields, across, rest }, words) => {
    const phrase = words.map((w) => w.word).join(' ');
    const out = [];
    const points = sum(words, fields);
    if (points) out.push({ page, points: points + (title.text === phrase ? 100 : 0), text: page.text });
    const under = headings.flatMap(({ heading, name, own, fields }) => {
      const points = words.some((w) => best(w, own)) && sum(words, fields);
      if (!points) return [];
      return { page, heading, points: points + (name.text === phrase ? 80 : 0), text: heading.body || page.summary };
    });
    out.push(...under.sort((a, b) => b.points - a.points).slice(0, 3));
    if (!out.length) {
      const points = sum(words, across);
      if (points) out.push({ page, points, text: rest });
    }
    return out;
  };

  return (pages) => {
    const index = pages.map(prepare);
    const vocabulary = new Set(index.flatMap((p) => p.across.flatMap((f) => [...f.words])));
    const find = (words) => index.flatMap((p) => entries(p, words)).sort((a, b) => b.points - a.points);

    const fitsSomewhere = (word) => index.some((p) => p.across.some((f) => fit(word, f)));
    const exact = (word) => ({ word, near: new Map() });
    // typed is word with the words of the index one edit from it. A short word has none.
    const typed = (word) => {
      const near = new Map();
      for (const other of word.length < 4 ? [] : vocabulary) {
        const how = close(word, other);
        if (how) near.set(other, how);
      }
      return { word, near };
    };

    return (query) => {
      const text = fold(query.normalize('NFC')).trim();
      if (!text) return { results: [], marks: [] };
      // Each pass runs only when the ones before found nothing: so a typo never buries an exact result, nor
      // comes between two of them, also once results are grouped by section.
      // Without the punctuation around a word, but --dry-run and .plans keep their start, and C++ and C# their end.
      const trim = (word) => word.replace(/^[^\p{L}\p{N}./~-]+|[^\p{L}\p{N}+#]+$/gu, '');
      // Such an end is part of the name: split, C++ would be c.
      const named = (word) => /[+#]$/.test(word);
      const parts = text.split(/\s+/).flatMap((word) => (named(trim(word)) ? [trim(word)] : split(word)));
      const passes = [
        () => text.split(/\s+/).map(trim).filter(Boolean).map(exact),
        () => parts.map(exact), // without any punctuation
        () => parts.map((word) => (named(word) || fitsSomewhere(word) ? exact(word) : typed(word))),
        () => parts.map((word) => (named(word) ? exact(word) : typed(word))), // a typo can be a word too, such as form for from
      ];
      let words = [];
      let results = [];
      for (const pass of passes) {
        words = pass();
        results = words.length ? find(words) : [];
        if (results.length) break;
      }
      const marks = new Set(words.flatMap((w) => [w.word, ...w.near.keys()]));
      return { results, marks: [...marks].sort((a, b) => b.length - a.length) };
    };
  };
})();
