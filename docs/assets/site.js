(function () {
  var content = document.querySelector('article.content');
  if (!content) return;

  function buildFaqAccordion() {
    var faqId = content.getAttribute('data-faq-id');
    if (!faqId) return;
    var heading = document.getElementById(faqId);
    if (!heading || heading.parentNode !== content) return;

    var nodes = [];
    var cursor = heading.nextElementSibling;
    while (cursor && cursor.tagName !== 'H2' && cursor.tagName !== 'HR' && !cursor.classList.contains('back-to-top')) {
      nodes.push(cursor);
      cursor = cursor.nextElementSibling;
    }

    var firstH3Index = -1;
    for (var i = 0; i < nodes.length; i++) {
      if (nodes[i].tagName === 'H3') {
        firstH3Index = i;
        break;
      }
    }
    if (firstH3Index === -1) return;

    // Hide the plain-Markdown FAQ link list that precedes the questions;
    // the collapsed summaries serve as the question index when JS is active.
    for (var j = 0; j < firstH3Index; j++) {
      if (nodes[j].tagName === 'UL') {
        nodes[j].hidden = true;
      }
    }

    var list = document.createElement('div');
    list.className = 'faq-list';

    var k = firstH3Index;
    while (k < nodes.length) {
      var node = nodes[k];
      if (node.tagName !== 'H3') {
        k++;
        continue;
      }

      var details = document.createElement('details');
      details.className = 'faq-item';
      if (node.id) {
        details.id = node.id;
        node.removeAttribute('id');
      }

      var summary = document.createElement('summary');
      summary.appendChild(node);
      details.appendChild(summary);

      var body = document.createElement('div');
      body.className = 'faq-body';
      k++;
      while (k < nodes.length && nodes[k].tagName !== 'H3') {
        body.appendChild(nodes[k]);
        k++;
      }
      details.appendChild(body);
      list.appendChild(details);
    }

    content.insertBefore(list, cursor);
  }

  function enhanceTablesAndCode() {
    var tables = content.querySelectorAll('table');
    for (var i = 0; i < tables.length; i++) {
      var table = tables[i];
      if (table.parentNode && table.parentNode.classList && table.parentNode.classList.contains('table-wrap')) {
        continue;
      }
      var wrap = document.createElement('div');
      wrap.className = 'table-wrap';
      wrap.setAttribute('tabindex', '0');
      wrap.setAttribute('role', 'region');
      var firstHeader = table.querySelector('thead th');
      if (firstHeader && firstHeader.textContent.trim()) {
        wrap.setAttribute('aria-label', firstHeader.textContent.trim());
      }
      table.parentNode.insertBefore(wrap, table);
      wrap.appendChild(table);
    }

    var pres = content.querySelectorAll('pre');
    for (var j = 0; j < pres.length; j++) {
      if (!pres[j].hasAttribute('tabindex')) {
        pres[j].setAttribute('tabindex', '0');
      }
    }
  }

  function openTargetDetails(rawHash, moveFocus) {
    var id = decodeURIComponent((rawHash || '').replace(/^#/, ''));
    if (!id) return;
    var el = document.getElementById(id);
    if (!el) return;
    var details = el.tagName === 'DETAILS' ? el : el.closest('details');
    if (details) {
      details.open = true;
    }
    el.scrollIntoView();
    if (moveFocus) {
      var focusTarget = details ? details.querySelector('summary') : el;
      if (focusTarget) {
        if (focusTarget.tagName !== 'SUMMARY') {
          focusTarget.setAttribute('tabindex', '-1');
        }
        focusTarget.focus({ preventScroll: true });
      }
    }
  }

  buildFaqAccordion();
  enhanceTablesAndCode();

  document.addEventListener('click', function (e) {
    var link = e.target.closest('a');
    if (!link) return;
    var href = link.getAttribute('href') || '';
    if (href.charAt(0) === '#' && href.length > 1) {
      var id = decodeURIComponent(href.slice(1));
      var el = document.getElementById(id);
      if (el) {
        var details = el.tagName === 'DETAILS' ? el : el.closest('details');
        if (details) {
          details.open = true;
        }
      }
      if (decodeURIComponent(window.location.hash) === href) {
        e.preventDefault();
        openTargetDetails(href, true);
      }
    }
  });

  window.addEventListener('hashchange', function () {
    openTargetDetails(window.location.hash, true);
  });

  if (window.location.hash) {
    openTargetDetails(window.location.hash, false);
  }
})();
