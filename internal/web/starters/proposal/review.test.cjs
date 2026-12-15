const test = require('node:test');
const assert = require('node:assert/strict');
const review = require('./review.js');

test('captures quote context and resolves unchanged anchor', () => {
  const text = 'Opening detail. The important claim is supported. Closing detail.';
  const start = text.indexOf('important claim');
  const anchor = review.contextFor(text, start, start + 'important claim'.length);
  assert.equal(anchor.quote, 'important claim');
  assert.deepEqual(review.resolveAnchor(text, anchor), {
    status: 'anchored', start, end: start + 'important claim'.length,
  });
});

test('identifies moved text and does not bind missing quote', () => {
  const original = 'Alpha sentence. Keep this exact phrase. Omega sentence.';
  const start = original.indexOf('Keep');
  const anchor = review.contextFor(original, start, start + 'Keep this exact phrase.'.length);
  assert.equal(review.resolveAnchor('New introduction. ' + original, anchor).status, 'moved');
  assert.equal(review.resolveAnchor('Alpha sentence. A different phrase. Omega sentence.', anchor).status, 'orphan');
});

test('uses saved context to distinguish repeated quotes', () => {
  const anchor = { quote: 'repeat', start: 20, end: 26, prefix: 'right ', suffix: ' here' };
  const text = 'left repeat there; right repeat here';
  const found = review.resolveAnchor(text, anchor);
  assert.equal(found.status, 'moved');
  assert.equal(text.slice(found.start, found.end), 'repeat');
  assert.equal(text.slice(found.start - 6, found.start), 'right ');
});

test('ambiguous identical candidates without context are reported moved', () => {
  const result = review.resolveAnchor('word  word', { quote: 'word', start: 3, prefix: '', suffix: '' });
  assert.equal(result.status, 'moved');
});
