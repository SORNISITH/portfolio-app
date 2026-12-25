const form = document.querySelector('#contact form'), state = form.querySelector('[role=status]');
form.addEventListener('submit', async event => {
  event.preventDefault();
  const button = form.querySelector('button');
  button.disabled = true;
  try {
    const answer = await fetch('/api/contact', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(Object.fromEntries(new FormData(form))) });
    const out = await answer.json().catch(() => ({}));
    if (!answer.ok) throw new Error(out.error || 'Not sent, try again.');
    form.reset();
    state.textContent = 'Thank you, your message is here. I answer by email.';
  } catch (error) { state.textContent = error instanceof TypeError ? 'No connection, try again.' : error.message; }
  button.disabled = false;
});
