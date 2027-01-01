(function () {
  var STRINGS = {
    ja: {
      classicMode: 'クラシックモード',
      normalMode: '通常モード',
      back: 'もどる',
      hint: '↑↓ えらぶ　Enter けってい　Esc もどる'
    },
    en: {
      classicMode: 'Classic mode',
      normalMode: 'Normal mode',
      back: 'Back',
      hint: '↑↓ Move   Enter Select   Esc Back'
    }
  };

  var STORAGE_KEY = '7dp-guide-mode';
  var root = document.documentElement;
  var lang = (root.lang || '').toLowerCase().indexOf('ja') === 0 ? 'ja' : 'en';
  var t = STRINGS[lang];
  var toggleBtn = document.getElementById('classic-toggle');
  if (!toggleBtn) return;

  var stage = null;
  var stack = [];
  var guide = null;
  var lastOpenedItemId = null;
  var historyDepth = 0;
  var pendingGoTimer = null;
  var titleSeq = 0;

  function isClassic() {
    return root.getAttribute('data-guide-mode') === 'classic';
  }

  function syncToggleButton() {
    var classic = isClassic();
    toggleBtn.textContent = classic ? t.normalMode : t.classicMode;
    toggleBtn.setAttribute('aria-pressed', classic ? 'true' : 'false');
  }

  function cloneWithoutIds(node) {
    var copy = node.cloneNode(true);
    if (copy.removeAttribute) copy.removeAttribute('id');
    if (copy.querySelectorAll) {
      var keyed = copy.querySelectorAll('[id]');
      for (var i = 0; i < keyed.length; i++) {
        keyed[i].removeAttribute('id');
      }
    }
    return copy;
  }

  // Collect body nodes following an h3, handling both FAQ details/summary and flat Markdown.
  function collectBodyNodes(h3) {
    var nodes = [];
    var details = h3.closest('details');
    var summary = h3.closest('summary');
    if (details && summary && summary.parentElement === details) {
      var child = details.firstElementChild;
      while (child) {
        if (child !== summary) {
          if (child.classList && child.classList.contains('faq-body')) {
            var inner = child.firstElementChild;
            while (inner) {
              nodes.push(inner);
              inner = inner.nextElementSibling;
            }
          } else {
            nodes.push(child);
          }
        }
        child = child.nextElementSibling;
      }
      return nodes;
    }

    var cursor = h3.nextElementSibling;
    while (cursor) {
      if (
        cursor.tagName === 'H2' ||
        cursor.tagName === 'H3' ||
        cursor.tagName === 'HR' ||
        (cursor.classList && cursor.classList.contains('back-to-top')) ||
        (cursor.querySelector && cursor.querySelector('h2, h3'))
      ) {
        break;
      }
      nodes.push(cursor);
      cursor = cursor.nextElementSibling;
    }
    return nodes;
  }

  function parseGuide() {
    var article = document.querySelector('article.content');
    if (!article) return null;

    var h1 = article.querySelector('h1');
    var title = h1 ? h1.textContent.trim() : document.title;
    var headings = article.querySelectorAll('h2, h3');
    var sections = [];
    var sectionById = Object.create(null);
    var itemById = Object.create(null);
    var currentSection = null;

    for (var i = 0; i < headings.length; i++) {
      var el = headings[i];
      if (el.tagName === 'H2') {
        var secId = el.id || 'section-' + sections.length;
        currentSection = {
          id: secId,
          title: el.textContent.trim(),
          items: []
        };
        sections.push(currentSection);
        sectionById[secId] = currentSection;
      } else if (el.tagName === 'H3' && currentSection) {
        var details = el.closest('details');
        var itemId = el.id || (details && details.id) || (currentSection.id + '-' + currentSection.items.length);
        var item = {
          id: itemId,
          title: el.textContent.trim(),
          section: currentSection,
          scrollEl: details || el,
          bodyNodes: collectBodyNodes(el)
        };
        currentSection.items.push(item);
        itemById[itemId] = item;
      }
    }

    var langLinks = [];
    var anchors = document.querySelectorAll('.lang-switch a[href]');
    for (var j = 0; j < anchors.length; j++) {
      langLinks.push(anchors[j]);
    }

    return {
      title: title,
      sections: sections,
      sectionById: sectionById,
      itemById: itemById,
      langLinks: langLinks
    };
  }

  function decodeHash(raw) {
    var s = (raw || '').replace(/^#/, '');
    if (!s) return '';
    try {
      return decodeURIComponent(s);
    } catch (e) {
      return s;
    }
  }

  function baseUrl() {
    return window.location.href.split('#')[0];
  }

  function urlForEntry(entry) {
    if (!entry || entry.type === 'main') return baseUrl();
    return '#' + encodeURIComponent(entry.id);
  }

  function serializeStack(list) {
    var out = [];
    for (var i = 0; i < list.length; i++) {
      var w = list[i];
      out.push({
        type: w.type,
        id: w.id || '',
        cursorIndex: w.cursorIndex || 0
      });
    }
    return out;
  }

  function writeHistory(list, replace) {
    var nextDepth = replace ? historyDepth : historyDepth + 1;
    var state = { classicStack: serializeStack(list), depth: nextDepth };
    var url = urlForEntry(list[list.length - 1]);
    try {
      if (replace) {
        history.replaceState(state, '', url);
      } else {
        history.pushState(state, '', url);
        historyDepth = nextDepth;
      }
    } catch (e) {}
  }

  function clearPendingGo() {
    if (pendingGoTimer !== null) {
      clearTimeout(pendingGoTimer);
      pendingGoTimer = null;
    }
  }

  function readClassicState(st) {
    if (!st || !Array.isArray(st.classicStack) || st.classicStack.length === 0) return null;
    var specs = [];
    for (var i = 0; i < st.classicStack.length; i++) {
      var s = st.classicStack[i];
      if (!s || typeof s !== 'object') break;
      var ok =
        s.type === 'main' ||
        (s.type === 'section' && s.id && guide.sectionById[s.id]) ||
        (s.type === 'item' && s.id && guide.itemById[s.id]);
      if (!ok) break;
      specs.push({
        type: s.type,
        id: s.type === 'main' ? '' : s.id,
        cursorIndex: typeof s.cursorIndex === 'number' ? s.cursorIndex : 0
      });
    }
    return {
      specs: specs.length > 0 ? specs : [{ type: 'main', id: '', cursorIndex: 0 }],
      depth: typeof st.depth === 'number' && st.depth >= 0 ? st.depth : 0
    };
  }

  function layoutWindows() {
    if (!stage) return;
    var vw = window.innerWidth;
    var isWide = vw >= 640;
    var maxSteps = isWide ? 4 : 3;
    var dx = isWide ? 36 : 14;
    var dy = isWide ? 36 : 28;
    var baseTop = isWide ? 28 : 12;
    var rightGap = isWide ? 24 : 10;
    var baseLeft = isWide ? Math.max(24, Math.floor((vw - 780) / 2)) : 10;

    for (var i = 0; i < stack.length; i++) {
      var w = stack[i];
      var step = i <= maxSteps ? i : 1 + ((i - 1) % maxSteps);
      var left = baseLeft + step * dx;
      var top = baseTop + step * dy;
      var availW = Math.max(220, vw - left - rightGap);
      var desiredW;

      if (isWide) {
        if (w.type === 'main') desiredW = Math.min(440, availW);
        else if (w.type === 'section') desiredW = Math.min(540, availW);
        else desiredW = Math.min(680, availW);
      } else {
        if (w.type === 'main') desiredW = Math.min(340, availW);
        else desiredW = availW;
      }

      w.wrap.style.setProperty('--win-left', left + 'px');
      w.wrap.style.setProperty('--win-top', top + 'px');
      w.wrap.style.setProperty('--win-width', desiredW + 'px');
      w.wrap.style.setProperty('--win-right-gap', rightGap + 'px');
      w.wrap.style.zIndex = String(10 + i);
      updateMoreIndicator(w);
    }
  }

  function updateMoreIndicator(w) {
    if (!w || !w.bodyEl || !w.moreEl) return;
    var remaining = w.bodyEl.scrollHeight - w.bodyEl.clientHeight - w.bodyEl.scrollTop;
    w.moreEl.classList.toggle('is-visible', remaining > 4);
  }

  function setCursor(w, idx, moveFocus) {
    if (!w || !w.menuItems || w.menuItems.length === 0) return;
    var len = w.menuItems.length;
    var next = ((idx % len) + len) % len;
    w.cursorIndex = next;
    for (var i = 0; i < len; i++) {
      var el = w.menuItems[i];
      if (i === next) {
        el.setAttribute('data-cursor', 'true');
      } else {
        el.removeAttribute('data-cursor');
      }
    }
    var target = w.menuItems[next];
    if (moveFocus && target) {
      target.focus({ preventScroll: true });
      if (target.scrollIntoView) {
        target.scrollIntoView({ block: 'nearest' });
      }
    }
  }

  function updateTopState() {
    for (var i = 0; i < stack.length; i++) {
      var w = stack[i];
      var isTop = i === stack.length - 1;
      w.wrap.classList.toggle('is-top', isTop);
      if (isTop) {
        w.winEl.removeAttribute('inert');
        w.winEl.setAttribute('role', 'dialog');
        w.winEl.setAttribute('aria-modal', 'true');
      } else {
        w.winEl.setAttribute('inert', '');
        w.winEl.removeAttribute('role');
        w.winEl.removeAttribute('aria-modal');
      }
    }
  }

  function focusTopWindow() {
    if (stack.length === 0) return;
    var top = stack[stack.length - 1];
    if (top.menuItems && top.menuItems.length > 0) {
      setCursor(top, top.cursorIndex || 0, true);
    } else if (top.bodyEl) {
      top.bodyEl.focus({ preventScroll: true });
    }
  }

  function addItem(winObj, list, el) {
    var itemIdx = winObj.menuItems.length;
    el.className = 'classic-item';
    function moveCursor() {
      if (stack[stack.length - 1] === winObj) setCursor(winObj, itemIdx, false);
    }
    el.addEventListener('mouseenter', moveCursor);
    el.addEventListener('focus', moveCursor);
    el.addEventListener('click', function () {
      winObj.cursorIndex = itemIdx;
    });
    var li = document.createElement('li');
    li.appendChild(el);
    list.appendChild(li);
    winObj.menuItems.push(el);
    return el;
  }

  function buildWindow(spec, isRestored) {
    var wrap = document.createElement('div');
    wrap.className = 'classic-win-wrap' + (isRestored ? ' is-restored' : '');

    var winEl = document.createElement('div');
    winEl.className = 'classic-win';
    var titleId = 'classic-win-title-' + (++titleSeq);
    winEl.setAttribute('aria-labelledby', titleId);

    var head = document.createElement('div');
    head.className = 'classic-win-head';

    var titleEl = document.createElement('h2');
    titleEl.className = 'classic-win-title';
    titleEl.id = titleId;

    var backBtn = null;
    if (spec.type !== 'main') {
      backBtn = document.createElement('button');
      backBtn.type = 'button';
      backBtn.className = 'classic-back-btn';
      backBtn.textContent = t.back;
      backBtn.addEventListener('click', function () {
        closeTopWindow();
      });
    }

    head.appendChild(titleEl);
    if (backBtn) head.appendChild(backBtn);

    var sep = document.createElement('div');
    sep.className = 'classic-win-sep';
    sep.setAttribute('aria-hidden', 'true');

    var bodyEl = document.createElement('div');
    bodyEl.className = 'classic-win-body';
    bodyEl.setAttribute('tabindex', '-1');

    var moreEl = document.createElement('div');
    moreEl.className = 'classic-more';
    moreEl.setAttribute('aria-hidden', 'true');

    var scrim = document.createElement('div');
    scrim.className = 'classic-win-scrim';
    scrim.setAttribute('aria-hidden', 'true');

    var winObj = {
      type: spec.type,
      id: spec.id || '',
      cursorIndex: spec.cursorIndex || 0,
      wrap: wrap,
      winEl: winEl,
      bodyEl: bodyEl,
      moreEl: moreEl,
      backBtn: backBtn,
      menuItems: []
    };

    scrim.addEventListener('click', function () {
      var idx = stack.indexOf(winObj);
      if (idx !== -1 && idx < stack.length - 1) {
        popToIndex(idx);
      }
    });

    if (spec.type === 'main') {
      titleEl.textContent = guide.title;
      bodyEl.classList.add('is-menu-body');
      var list = document.createElement('ul');
      list.className = 'classic-menu';

      guide.sections.forEach(function (sec) {
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.textContent = sec.title;
        addItem(winObj, list, btn).addEventListener('click', function () {
          openSection(sec.id);
        });
      });

      var divLi = document.createElement('li');
      divLi.setAttribute('aria-hidden', 'true');
      var hr = document.createElement('hr');
      hr.className = 'classic-divider';
      divLi.appendChild(hr);
      list.appendChild(divLi);

      guide.langLinks.forEach(function (origLink) {
        var a = document.createElement('a');
        a.href = origLink.getAttribute('href');
        a.textContent = origLink.textContent.trim();
        if (origLink.lang) a.lang = origLink.lang;
        addItem(winObj, list, a);
      });

      var exitBtn = document.createElement('button');
      exitBtn.type = 'button';
      exitBtn.textContent = t.normalMode;
      addItem(winObj, list, exitBtn).addEventListener('click', exitClassic);

      bodyEl.appendChild(list);
      setCursor(winObj, winObj.cursorIndex, false);
    } else if (spec.type === 'section') {
      var sec = guide.sectionById[spec.id];
      if (!sec) return null;
      titleEl.textContent = sec.title;
      bodyEl.classList.add('is-menu-body');
      var secList = document.createElement('ul');
      secList.className = 'classic-menu';

      sec.items.forEach(function (item) {
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.textContent = item.title;
        addItem(winObj, secList, btn).addEventListener('click', function () {
          openItem(item.id);
        });
      });

      bodyEl.appendChild(secList);
      setCursor(winObj, winObj.cursorIndex, false);
    } else if (spec.type === 'item') {
      var item = guide.itemById[spec.id];
      if (!item) return null;
      titleEl.textContent = item.title;
      var contentBox = document.createElement('div');
      contentBox.className = 'classic-body';
      for (var n = 0; n < item.bodyNodes.length; n++) {
        contentBox.appendChild(cloneWithoutIds(item.bodyNodes[n]));
      }
      contentBox.addEventListener('click', function (e) {
        var link = e.target.closest('a[href]');
        if (!link) return;
        var href = link.getAttribute('href') || '';
        if (href.charAt(0) === '#' && href.length > 1) {
          e.preventDefault();
          e.stopPropagation();
          var targetId = decodeHash(href);
          if (guide.itemById[targetId]) {
            openItem(targetId);
          } else if (guide.sectionById[targetId]) {
            openSection(targetId);
          }
        }
      });
      bodyEl.appendChild(contentBox);
      lastOpenedItemId = item.id;
    }

    bodyEl.addEventListener('scroll', function () {
      updateMoreIndicator(winObj);
    });

    winEl.appendChild(head);
    winEl.appendChild(sep);
    winEl.appendChild(bodyEl);
    winEl.appendChild(moreEl);
    wrap.appendChild(winEl);
    wrap.appendChild(scrim);
    return winObj;
  }

  function trimStack(len) {
    while (stack.length > len) {
      var removed = stack.pop();
      if (removed && removed.wrap.parentNode) {
        removed.wrap.parentNode.removeChild(removed.wrap);
      }
    }
  }

  function pushWindow(spec) {
    if (pendingGoTimer !== null || !stage) return;
    var winObj = buildWindow(spec, false);
    if (!winObj) return;
    stack.push(winObj);
    stage.appendChild(winObj.wrap);
    updateTopState();
    layoutWindows();
    writeHistory(stack, false);
    focusTopWindow();
    requestAnimationFrame(function () {
      updateMoreIndicator(winObj);
    });
  }

  function openSection(sectionId) {
    if (!guide || !guide.sectionById[sectionId]) return;
    pushWindow({ type: 'section', id: sectionId, cursorIndex: 0 });
  }

  function openItem(itemId) {
    if (!guide || !guide.itemById[itemId]) return;
    pushWindow({ type: 'item', id: itemId });
  }

  function popToIndex(targetIdx) {
    if (pendingGoTimer !== null) return;
    if (targetIdx < 0 || targetIdx >= stack.length - 1) return;
    var diff = stack.length - 1 - targetIdx;
    if (diff <= historyDepth) {
      pendingGoTimer = setTimeout(function () {
        pendingGoTimer = null;
      }, 500);
      try {
        history.go(-diff);
        return;
      } catch (e) {
        clearPendingGo();
      }
    }
    trimStack(targetIdx + 1);
    historyDepth = 0;
    writeHistory(stack, true);
    updateTopState();
    layoutWindows();
    focusTopWindow();
  }

  function closeTopWindow() {
    if (stack.length <= 1) return;
    popToIndex(stack.length - 2);
  }

  function buildSpecsForHash(rawHash) {
    var targetId = decodeHash(rawHash);
    if (!targetId) {
      return [{ type: 'main', cursorIndex: 0 }];
    }
    if (guide.itemById[targetId]) {
      var item = guide.itemById[targetId];
      var sec = item.section;
      var secIdx = guide.sections.indexOf(sec);
      var itemIdx = sec.items.indexOf(item);
      return [
        { type: 'main', cursorIndex: Math.max(0, secIdx) },
        { type: 'section', id: sec.id, cursorIndex: Math.max(0, itemIdx) },
        { type: 'item', id: item.id }
      ];
    }
    if (guide.sectionById[targetId]) {
      var s = guide.sectionById[targetId];
      var sIdx = guide.sections.indexOf(s);
      return [
        { type: 'main', cursorIndex: Math.max(0, sIdx) },
        { type: 'section', id: s.id, cursorIndex: 0 }
      ];
    }
    return [{ type: 'main', cursorIndex: 0 }];
  }

  function syncToSpecs(specs) {
    if (!stage || !specs || specs.length === 0) return;

    var common = 0;
    while (
      common < stack.length &&
      common < specs.length &&
      stack[common].type === specs[common].type &&
      (stack[common].id || '') === (specs[common].id || '')
    ) {
      common++;
    }

    trimStack(common);

    for (var i = common; i < specs.length; i++) {
      var w = buildWindow(specs[i], false);
      if (w) {
        stack.push(w);
        stage.appendChild(w.wrap);
      }
    }

    updateTopState();
    layoutWindows();
    focusTopWindow();
  }

  function getFocusableIn(container) {
    var nodes = container.querySelectorAll('a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])');
    var list = [];
    for (var i = 0; i < nodes.length; i++) {
      if (nodes[i].offsetParent !== null) list.push(nodes[i]);
    }
    return list;
  }

  function onKeyDown(e) {
    if (!isClassic() || stack.length === 0) return;
    var top = stack[stack.length - 1];

    if (e.key === 'Escape' || e.key === 'Backspace') {
      if (stack.length > 1) {
        e.preventDefault();
        closeTopWindow();
      }
      return;
    }

    if (e.key === 'Tab') {
      var focusables = getFocusableIn(top.winEl);
      if (focusables.length === 0) {
        e.preventDefault();
        top.bodyEl.focus({ preventScroll: true });
        return;
      }
      var first = focusables[0];
      var last = focusables[focusables.length - 1];
      if (e.shiftKey) {
        if (document.activeElement === first || !top.winEl.contains(document.activeElement)) {
          e.preventDefault();
          last.focus({ preventScroll: true });
        }
      } else {
        if (document.activeElement === last || !top.winEl.contains(document.activeElement)) {
          e.preventDefault();
          first.focus({ preventScroll: true });
        }
      }
      return;
    }

    if (top.menuItems && top.menuItems.length > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setCursor(top, top.cursorIndex + 1, true);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setCursor(top, top.cursorIndex - 1, true);
      } else if (e.key === 'Home') {
        e.preventDefault();
        setCursor(top, 0, true);
      } else if (e.key === 'End') {
        e.preventDefault();
        setCursor(top, top.menuItems.length - 1, true);
      } else if (e.key === 'Enter') {
        if (document.activeElement === top.backBtn) return;
        var active = top.menuItems[top.cursorIndex];
        if (active) {
          e.preventDefault();
          active.click();
        }
      }
    } else if (top.bodyEl) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        top.bodyEl.scrollTop += 64;
        updateMoreIndicator(top);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        top.bodyEl.scrollTop -= 64;
        updateMoreIndicator(top);
      }
    }
  }

  function onFocusIn(e) {
    if (!isClassic() || stack.length === 0) return;
    var top = stack[stack.length - 1];
    if (!top.winEl.contains(e.target)) {
      focusTopWindow();
    }
  }

  function onPopState(e) {
    clearPendingGo();
    if (!isClassic() || !stage) return;
    var savedState = readClassicState(e.state);
    if (savedState) {
      historyDepth = savedState.depth;
      syncToSpecs(savedState.specs);
    } else {
      var specs = buildSpecsForHash(window.location.hash);
      historyDepth = 0;
      syncToSpecs(specs);
      writeHistory(stack, true);
    }
  }

  function onResize() {
    if (isClassic()) layoutWindows();
  }

  function destroyStage() {
    clearPendingGo();
    if (stage && stage.parentNode) {
      stage.parentNode.removeChild(stage);
    }
    stage = null;
    stack = [];
    historyDepth = 0;
  }

  function fallbackToNormal() {
    destroyStage();
    root.removeAttribute('data-guide-mode');
    root.removeAttribute('data-classic-ready');
    syncToggleButton();
  }

  function enterClassic(fromInitialLoad) {
    try {
      guide = parseGuide();
      if (!guide || guide.sections.length === 0) {
        fallbackToNormal();
        return;
      }

      destroyStage();
      lastOpenedItemId = null;
      root.setAttribute('data-guide-mode', 'classic');

      stage = document.createElement('div');
      stage.className = 'classic-stage';

      var hint = document.createElement('div');
      hint.className = 'classic-hint';
      hint.textContent = t.hint;
      hint.setAttribute('aria-hidden', 'true');
      stage.appendChild(hint);

      document.body.appendChild(stage);

      var savedState = null;
      if (fromInitialLoad) {
        try {
          savedState = readClassicState(history.state);
        } catch (e) {}
      }
      var specs = savedState
        ? savedState.specs
        : (fromInitialLoad ? buildSpecsForHash(window.location.hash) : [{ type: 'main', cursorIndex: 0 }]);
      for (var i = 0; i < specs.length; i++) {
        var w = buildWindow(specs[i], fromInitialLoad && i < specs.length - 1);
        if (w) {
          stack.push(w);
          stage.appendChild(w.wrap);
        }
      }

      updateTopState();
      layoutWindows();
      root.setAttribute('data-classic-ready', 'true');
      syncToggleButton();

      try {
        localStorage.setItem(STORAGE_KEY, 'classic');
      } catch (e) {}

      if (savedState) {
        historyDepth = savedState.depth;
      } else {
        historyDepth = 0;
        writeHistory(stack.slice(0, 1), true);
        for (var j = 2; j <= stack.length; j++) {
          writeHistory(stack.slice(0, j), false);
        }
      }

      focusTopWindow();
      requestAnimationFrame(function () {
        for (var k = 0; k < stack.length; k++) {
          updateMoreIndicator(stack[k]);
        }
      });
    } catch (err) {
      fallbackToNormal();
    }
  }

  function exitClassic() {
    var targetId = lastOpenedItemId;
    var scrollEl = targetId && guide && guide.itemById[targetId] ? guide.itemById[targetId].scrollEl : null;

    destroyStage();
    root.removeAttribute('data-guide-mode');
    root.removeAttribute('data-classic-ready');
    syncToggleButton();

    try {
      localStorage.removeItem(STORAGE_KEY);
    } catch (e) {}

    if (scrollEl) {
      var details = scrollEl.tagName === 'DETAILS' ? scrollEl : scrollEl.closest('details');
      if (details) details.open = true;
      try {
        history.replaceState(null, '', '#' + encodeURIComponent(targetId));
      } catch (e) {}
      scrollEl.scrollIntoView();
    } else {
      try {
        history.replaceState(null, '', baseUrl());
      } catch (e) {}
      window.scrollTo(0, 0);
    }
  }

  document.addEventListener('keydown', onKeyDown);
  document.addEventListener('focusin', onFocusIn);
  window.addEventListener('popstate', onPopState);
  // Jumping to a hash moves focus out of the window after popstate.
  window.addEventListener('hashchange', function () {
    if (isClassic()) focusTopWindow();
  });
  window.addEventListener('resize', onResize);

  toggleBtn.addEventListener('click', function () {
    if (isClassic()) {
      exitClassic();
    } else {
      enterClassic(false);
    }
  });

  syncToggleButton();
  toggleBtn.hidden = false;

  var savedClassic = false;
  try {
    savedClassic = localStorage.getItem(STORAGE_KEY) === 'classic';
  } catch (e) {}

  if (isClassic() || savedClassic) {
    enterClassic(true);
  }
})();
