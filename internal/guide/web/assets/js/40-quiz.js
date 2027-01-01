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
      result.append(el('strong', {}, right ? texts.right : texts.wrong), ' ', why, right ? '' : ` ${texts.again}`);
    }
    score.textContent = filled(texts.score, { n: forms.filter((f) => f.dataset.result === 'right').length, all: forms.length });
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
