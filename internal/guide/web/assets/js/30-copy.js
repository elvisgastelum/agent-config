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
    const button = el('button', { type: 'button' }, texts.copy);
    const box = el('div', { className: 'code' });
    code.parentNode.replaceWith(box);
    box.append(code.parentNode, button);
    button.addEventListener('click', async () => {
      reset(); // first, so that a screen reader also says the second "Copied"
      let text = texts.copied;
      try {
        await navigator.clipboard.writeText(commands(code));
      } catch {
        text = texts.notCopied;
      }
      reset(); // of a button pressed during the wait
      button.textContent = text;
      said.textContent = text;
      const timer = setTimeout(() => reset(), 2000);
      reset = () => {
        clearTimeout(timer);
        button.textContent = texts.copy;
        said.textContent = '';
      };
    });
  }
}
