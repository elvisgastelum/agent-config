// Search, copy buttons and questions. The page works without them. Every text goes in as text: the
// content security policy refuses HTML from a script.
'use strict';

// The folder of the pages in the language of this one.
const site = new URL('.', document.querySelector('.brand').href);
const texts = JSON.parse(document.documentElement.dataset.texts);
const filled = (text, numbers) => text.replace(/\{(\w+)\}/g, (_, name) => numbers[name]);

// el makes an element. A string among the children becomes text.
const el = (name, properties = {}, ...children) => {
  const node = Object.assign(document.createElement(name), properties);
  node.append(...children);
  return node;
};

// fold is text in lower case without accents, letter by letter, so that a place in it is the same place in text.
const fold = (text) => text.replace(/[\u00c0-\u024f]/g, (letter) => letter.normalize('NFD')[0]).toLowerCase();
