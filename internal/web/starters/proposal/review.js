(function (root, factory) {
  var api = factory();
  if (typeof module === 'object' && module.exports) module.exports = api;
  if (root) root.ProposalReview = api;
})(typeof window !== 'undefined' ? window : null, function () {
  'use strict';

  function contextFor(text, start, end) {
    return { quote: text.slice(start, end), start: start, end: end,
      prefix: text.slice(Math.max(0, start - 40), start),
      suffix: text.slice(end, end + 40) };
  }

  // Resolve only exact quote matches. Context and old offset disambiguate repeats;
  // a missing quote is never rebound to nearby, unrelated text.
  function resolveAnchor(text, anchor) {
    if (!anchor || !anchor.quote) return { status: 'orphan', start: -1, end: -1 };
    var matches = [], at = 0;
    while ((at = text.indexOf(anchor.quote, at)) !== -1) {
      var end = at + anchor.quote.length;
      var prefix = text.slice(Math.max(0, at - (anchor.prefix || '').length), at);
      var suffix = text.slice(end, end + (anchor.suffix || '').length);
      var context = prefix === (anchor.prefix || '') && suffix === (anchor.suffix || '');
      matches.push({ start: at, end: end, context: context, distance: Math.abs(at - (anchor.start || 0)) });
      at = Math.max(end, at + 1);
    }
    if (!matches.length) return { status: 'orphan', start: -1, end: -1 };
    matches.sort(function (a, b) {
      return Number(b.context) - Number(a.context) || a.distance - b.distance;
    });
    var best = matches[0];
    if (matches.length > 1 && best.context === matches[1].context)
      return { status: 'moved', start: -1, end: -1 };
    return { status: best.context ? (best.start === anchor.start ? 'anchored' : 'moved') : 'moved', start: best.start, end: best.end };
  }

  function safeDate(value) {
    var date = new Date(value || 0);
    return isNaN(date.getTime()) ? 'date unknown' : date.toLocaleString();
  }

  function start() {
    var db = window.shared.db;
    var decisions = db.collection('proposal-decisions');
    var comments = db.collection('proposal-comments');
    var decisionList = document.getElementById('decision-list');
    var commentList = document.getElementById('comment-list');
    var decisionStatus = document.getElementById('decision-status');
    var reviewStatus = document.getElementById('review-status');
    var decisionForm = document.getElementById('decision-form');
    var commentForm = document.getElementById('comment-form');
    var pending = null, activeSection = null, closed = false, reloadVersion = 0;
    var decisionSub, commentSub;

    function copyRoot(section) { return section.querySelector('[data-review-copy]') || section; }
    function sectionText(section) { return copyRoot(section).textContent || ''; }
    function renderDecisions(docs) {
      decisionList.replaceChildren();
      docs.slice().sort(function (a, b) { return String(a.createdAt).localeCompare(String(b.createdAt)); }).forEach(function (doc) {
        var li = document.createElement('li');
        var text = document.createElement('p'); text.textContent = doc.text || '';
        var meta = document.createElement('small'); meta.className = 'comment-meta'; meta.textContent = 'RECORDED · ' + safeDate(doc.createdAt);
        li.append(text, meta); decisionList.append(li);
      });
    }
    function markAnchor(section, resolved) {
      if (resolved.start < 0) return;
      var walker = document.createTreeWalker(copyRoot(section), NodeFilter.SHOW_TEXT), nodes = [], node, cursor = 0;
      while ((node = walker.nextNode())) {
        var length = node.nodeValue.length;
        nodes.push({ node: node, start: cursor, end: cursor + length }); cursor += length;
      }
      nodes.forEach(function (item) {
        var from = Math.max(resolved.start, item.start), to = Math.min(resolved.end, item.end);
        if (from >= to) return;
        var range = document.createRange();
        range.setStart(item.node, from - item.start);
        range.setEnd(item.node, to - item.start);
        var mark = document.createElement('mark'); mark.className = 'review-anchor';
        range.surroundContents(mark);
      });
    }
    function renderComments(docs) {
      document.querySelectorAll('mark.review-anchor').forEach(function (mark) {
        mark.replaceWith(document.createTextNode(mark.textContent));
      });
      document.querySelectorAll('[data-comment-section]').forEach(function (section) { section.normalize(); });
      commentList.replaceChildren();
      docs.slice().sort(function (a, b) { return String(a.createdAt).localeCompare(String(b.createdAt)); }).forEach(function (doc) {
        var li = document.createElement('li');
        var meta = document.createElement('p'); meta.className = 'comment-meta';
        meta.textContent = (doc.resolved ? 'RESOLVED' : 'OPEN') + ' · ' + safeDate(doc.createdAt);
        var section = document.getElementById(doc.sectionId);
        if (section && !section.matches('[data-comment-section]')) section = null;
        var resolved = section ? (doc.anchor && doc.anchor.quote ? resolveAnchor(sectionText(section), doc.anchor) : { status: 'section', start: -1, end: -1 }) : { status: 'orphan', start: -1, end: -1 };
        var state = document.createElement('p'); state.className = 'anchor-state ' + (resolved.status === 'anchored' ? '' : resolved.status);
        state.textContent = resolved.status === 'section' ? 'Section-level comment' : resolved.status === 'anchored' ? 'Anchor found' : resolved.status === 'moved' ? 'MOVED — review the quoted text; anchor context changed.' : 'ORPHANED — section or exact quoted text no longer exists.';
        var quote = document.createElement('blockquote'); quote.className = 'comment-quote'; quote.textContent = doc.anchor && doc.anchor.quote ? '“' + doc.anchor.quote + '”' : 'Section-level comment';
        var body = document.createElement('p'); body.className = 'comment-body'; body.textContent = doc.text || '';
        li.append(meta, state, quote, body);
        if (section && resolved.status === 'anchored') markAnchor(section, resolved);
        if (!doc.resolved) {
          var button = document.createElement('button'); button.type = 'button'; button.textContent = 'Mark resolved';
          button.addEventListener('click', function () {
            button.disabled = true;
            comments.update(doc.id, { resolved: true }).then(reload).catch(function (error) { button.disabled = false; showCommentError(error); });
          });
          li.append(button);
        }
        commentList.append(li);
      });
    }
    function showCommentError(error) { reviewStatus.textContent = 'Could not save or load comments: ' + error.message; }
    function reload() {
      var version = ++reloadVersion;
      return Promise.all([decisions.list(), comments.list()]).then(function (values) {
        if (closed || version !== reloadVersion) return;
        renderDecisions(values[0]); renderComments(values[1]);
        decisionStatus.textContent = values[0].length + ' saved decision(s).';
        reviewStatus.textContent = values[1].length + ' saved comment(s). Listening for live updates.';
      }).catch(function (error) { if (!closed && version === reloadVersion) { reviewStatus.textContent = 'Could not load saved review data: ' + error.message; decisionStatus.textContent = 'Could not load decisions: ' + error.message; } });
    }
    function begin(anchor, section) {
      pending = anchor; activeSection = section;
      document.getElementById('anchor-preview').textContent = anchor.quote ? '“' + anchor.quote.slice(0, 100) + '”' : 'on ' + section.querySelector('h2').textContent;
      commentForm.hidden = false; document.getElementById('comment-text').focus();
    }

    decisionForm.addEventListener('submit', function (event) {
      event.preventDefault(); var input = document.getElementById('decision-text');
      var text = input.value.trim(); if (!text) return;
      decisions.create({ text: text }).then(function () { input.value = ''; decisionStatus.textContent = 'Decision saved to this site.'; reload(); })
        .catch(function (error) { decisionStatus.textContent = 'Could not save decision: ' + error.message; });
    });
    document.getElementById('comment-selection').addEventListener('click', function () {
      var selection = window.getSelection(); var text = selection && selection.toString();
      if (!text || !text.trim() || !selection.rangeCount) { reviewStatus.textContent = 'Select text in a section first, or use “Comment on this section”.'; return; }
      var range = selection.getRangeAt(0), section = range.commonAncestorContainer.nodeType === 1 ? range.commonAncestorContainer.closest('[data-comment-section]') : range.commonAncestorContainer.parentElement.closest('[data-comment-section]');
      if (!section || !section.id || !copyRoot(section).contains(range.startContainer) || !copyRoot(section).contains(range.endContainer)) { reviewStatus.textContent = 'Select proposal text, not a form or existing comment.'; return; }
      var whole = sectionText(section), before = range.cloneRange(); before.selectNodeContents(copyRoot(section)); before.setEnd(range.startContainer, range.startOffset);
      var start = before.toString().length; begin(contextFor(whole, start, start + text.length), section);
    });
    document.getElementById('comment-section').addEventListener('click', function () {
      var section = document.getElementById(document.getElementById('comment-section-target').value);
      if (!section || !section.matches('[data-comment-section]')) return;
      begin({ quote: '', start: 0, end: 0, prefix: '', suffix: '' }, section);
    });
    function cancelComment() { commentForm.hidden = true; pending = null; document.getElementById('comment-selection').focus(); }
    document.getElementById('cancel-comment').addEventListener('click', cancelComment);
    commentForm.addEventListener('keydown', function (event) { if (event.key === 'Escape') cancelComment(); });
    commentForm.addEventListener('submit', function (event) {
      event.preventDefault(); var input = document.getElementById('comment-text'), text = input.value.trim();
      if (!text || !pending || !activeSection) return;
      comments.create({ sectionId: activeSection.id, anchor: pending, text: text, resolved: false }).then(function () {
        input.value = ''; commentForm.hidden = true; reviewStatus.textContent = 'Comment saved to this site.'; pending = null; reload();
      }).catch(showCommentError);
    });
    reload();
    decisionSub = decisions.subscribe({ onCreate: reload, onUpdate: reload, onDelete: reload });
    commentSub = comments.subscribe({ onCreate: reload, onUpdate: reload, onDelete: reload });
    window.addEventListener('beforeunload', cleanup);
    function cleanup() { if (closed) return; closed = true; if (decisionSub) decisionSub.close(); if (commentSub) commentSub.close(); }
  }

  return { contextFor: contextFor, resolveAnchor: resolveAnchor, start: start };
});

if (typeof window !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', function () { window.ProposalReview.start(); });
  else window.ProposalReview.start();
}
