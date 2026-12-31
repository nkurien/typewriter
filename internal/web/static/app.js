const STORAGE = {
  lastSlug: 'typewriter.lastSlug',
  colorScheme: 'color-scheme',
  focusMode: 'typewriter.focusMode',
  typewriterMode: 'typewriter.typewriterMode',
  splitRatio: 'typewriter.splitRatio',
};

const state = {
  workspaceName: 'blog',
  workspaceMode: 'hugo',
  contentDir: 'content/posts',
  workspaces: [],
  posts: [],
  currentPost: null,
  tags: [],
  draft: true,
  rawYAMLMode: false,
  filterStatus: 'all',
  filterQuery: '',
  editVersion: 0,
  dirty: false,
  saving: false,
  saveQueued: false,
  saveTimer: null,
  savingStatusTimer: null,
  livePreviewTimer: null,
  lastLivePreviewAt: 0,
  livePreviewAbort: null,
  fullPreviewAbort: null,
  inputFrame: null,
  drawerDirty: false,
  typingTimer: null,
  previewReady: false,
  pendingPreview: null,
  disconnected: false,
  healthTimer: null,
};

const els = {
  app: document.getElementById('app'),
  btnDrawer: document.getElementById('btn-drawer'),
  postPath: document.getElementById('post-path-label'),
  saveStatus: document.getElementById('save-status'),
  disconnectBanner: document.getElementById('disconnect-banner'),
  btnCopyDraft: document.getElementById('btn-copy-draft'),
  btnRetryConnect: document.getElementById('btn-retry-connect'),
  btnTypewriter: document.getElementById('btn-typewriter'),
  btnFocus: document.getElementById('btn-focus'),
  btnTheme: document.getElementById('btn-theme'),
  workspaceSwitcher: document.getElementById('workspace-switcher'),
  newPostBtnLabel: document.getElementById('new-post-btn-label'),
  drawerSearch: document.getElementById('drawer-search'),
  drawerFilters: document.querySelectorAll('.filter-pill'),
  postList: document.getElementById('post-list'),
  workspaceSitePath: document.getElementById('workspace-site-path'),
  btnNewPost: document.getElementById('btn-new-post'),
  btnEmptyNew: document.getElementById('btn-empty-new'),
  editorPane: document.getElementById('editor-pane'),
  imageFileInput: document.getElementById('image-file-input'),
  emptyState: document.getElementById('empty-state'),
  editorDoc: document.getElementById('editor-document'),
  editorScroll: document.getElementById('editor-scroll'),
  structuredFM: document.getElementById('structured-frontmatter'),
  rawYAMLWrap: document.getElementById('raw-yaml-wrap'),
  fieldTitle: document.getElementById('field-title'),
  fieldDescription: document.getElementById('field-description'),
  fieldDate: document.getElementById('field-date'),
  statusDraft: document.getElementById('status-draft'),
  statusPublished: document.getElementById('status-published'),
  tagChips: document.getElementById('tag-chips'),
  tagInput: document.getElementById('tag-input'),
  btnRawYAML: document.getElementById('btn-raw-yaml'),
  btnStructuredYAML: document.getElementById('btn-structured-yaml'),
  fieldRawYAML: document.getElementById('field-raw-yaml'),
  rawYAMLError: document.getElementById('raw-yaml-error'),
  btnDeletePost: document.getElementById('btn-delete-post'),
  fieldBody: document.getElementById('field-body'),
  wordStats: document.getElementById('word-stats'),
  formatButtons: document.querySelectorAll('.fmt-btn'),
  splitDivider: document.getElementById('split-divider'),
  previewFrame: document.getElementById('preview-frame'),
  newPostDialog: document.getElementById('new-post-dialog'),
  newPostTitleHeading: document.getElementById('new-post-title'),
  newPostInput: document.getElementById('new-post-input'),
  newPostSlugPreview: document.getElementById('new-post-slug-preview'),
  newPostSubmitBtn: document.getElementById('btn-submit-new'),
  deletePostDialog: document.getElementById('delete-post-dialog'),
  deletePostMessage: document.getElementById('delete-post-message'),
};

const colorSchemeMeta = document.querySelector('meta[name="color-scheme"]');
const prefersDarkQuery = window.matchMedia('(prefers-color-scheme: dark)');

// ---------- Theme (two-state color-scheme toggle synced with PaperMod preview) ----------

function getSystemScheme() {
  return prefersDarkQuery.matches ? 'dark' : 'light';
}

function getStoredScheme() {
  try {
    const v = localStorage.getItem(STORAGE.colorScheme);
    return v === 'light' || v === 'dark' ? v : null;
  } catch {
    return null;
  }
}

function getResolvedScheme() {
  return getStoredScheme() ?? getSystemScheme();
}

function applyColorScheme(storedValue) {
  colorSchemeMeta.content = storedValue ?? 'light dark';
  const resolved = storedValue ?? getSystemScheme();
  syncPreviewTheme(resolved);
}

function toggleColorScheme() {
  const current = getResolvedScheme();
  const target = current === 'dark' ? 'light' : 'dark';
  const system = getSystemScheme();

  try {
    if (target === system) {
      localStorage.removeItem(STORAGE.colorScheme);
      applyColorScheme(null);
    } else {
      localStorage.setItem(STORAGE.colorScheme, target);
      applyColorScheme(target);
    }
  } catch {
    applyColorScheme(target);
  }
}

function syncPreviewTheme(resolved) {
  if (state.previewReady && els.previewFrame.contentWindow?.typewriterPreview) {
    els.previewFrame.contentWindow.typewriterPreview.setTheme(resolved);
  }
}

prefersDarkQuery.addEventListener('change', () => {
  // Never clear a stored override; only re-sync the preview iframe if following system.
  syncPreviewTheme(getResolvedScheme());
});

window.addEventListener('storage', (e) => {
  if (e.key === STORAGE.colorScheme) {
    applyColorScheme(getStoredScheme());
  }
});

// ---------- Server connection heartbeat & offline guard ----------

function isNetworkError(err) {
  return err instanceof TypeError || err?.name === 'TypeError';
}

function setDisconnected(isDown) {
  if (state.disconnected === isDown) return;
  state.disconnected = isDown;
  els.disconnectBanner.hidden = !isDown;

  if (isDown) {
    setSaveStatus('Disconnected', true);
    scheduleHealthCheck(2000);
  } else {
    setSaveStatus(state.dirty ? 'Reconnected, saving…' : 'Saved');
    scheduleHealthCheck(4000);
    if (state.dirty && state.currentPost) {
      flushSave();
    } else if (state.currentPost) {
      refreshPreview(state.currentPost.slug, 0, state.editVersion);
    }
  }
}

function scheduleHealthCheck(delayMs) {
  clearTimeout(state.healthTimer);
  state.healthTimer = setTimeout(checkServerHealth, delayMs);
}

async function checkServerHealth() {
  if (!state.disconnected && document.visibilityState === 'hidden') {
    scheduleHealthCheck(4000);
    return;
  }

  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 1800);
  try {
    const res = await fetch('/api/health', {
      cache: 'no-store',
      signal: controller.signal,
    });
    setDisconnected(!res.ok);
  } catch {
    setDisconnected(true);
  } finally {
    clearTimeout(timeout);
    scheduleHealthCheck(state.disconnected ? 2000 : 4000);
  }
}

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible') {
    checkServerHealth();
  }
});

// ---------- API helpers ----------

async function api(path, options = {}) {
  let res;
  try {
    res = await fetch(path, {
      headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
      ...options,
    });
  } catch (err) {
    if (isNetworkError(err)) {
      setDisconnected(true);
    }
    throw err;
  }
  if (state.disconnected) {
    setDisconnected(false);
  }
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`);
  }
  return data;
}

// ---------- Posts loading, workspaces & drawer ----------

function lastSlugKey() {
  return `${STORAGE.lastSlug}.${state.workspaceName}`;
}

function applyWorkspaceMeta(info) {
  state.workspaceName = info.workspaceName || 'blog';
  state.workspaceMode = info.workspaceMode || 'hugo';
  state.contentDir = info.contentDir || 'content/posts';
  state.workspaces = Array.isArray(info.workspaces) ? info.workspaces : [];

  const isMarkdown = state.workspaceMode === 'markdown';
  els.app.classList.toggle('mode-markdown', isMarkdown);
  els.newPostBtnLabel.textContent = isMarkdown ? '+ New entry' : '+ New post';
  els.drawerSearch.placeholder = isMarkdown ? 'Filter entries…' : 'Filter posts…';
  els.workspaceSitePath.textContent = info.sitePath || '';
  els.workspaceSitePath.title = info.sitePath || '';

  renderWorkspaceSwitcher();
}

function renderWorkspaceSwitcher() {
  if (state.workspaces.length <= 1) {
    els.workspaceSwitcher.hidden = true;
    els.workspaceSwitcher.replaceChildren();
    return;
  }

  els.workspaceSwitcher.hidden = false;
  els.workspaceSwitcher.replaceChildren();
  for (const ws of state.workspaces) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'workspace-tab';
    if (ws.active) btn.classList.add('is-active');
    btn.textContent = ws.name;
    btn.title = `${ws.name} (${ws.mode}): ${ws.path}`;
    btn.setAttribute('aria-pressed', String(Boolean(ws.active)));
    btn.addEventListener('click', () => {
      if (!ws.active) switchWorkspace(ws.name);
    });
    els.workspaceSwitcher.appendChild(btn);
  }
}

async function switchWorkspace(name) {
  if (state.dirty) {
    await flushSave();
  }
  setSaveStatus(`Switching to ${name}…`);
  try {
    const info = await api('/api/workspaces/active', {
      method: 'POST',
      body: JSON.stringify({ name }),
    });
    state.filterStatus = 'all';
    state.filterQuery = '';
    els.drawerSearch.value = '';
    els.drawerFilters.forEach((b) => b.classList.toggle('is-active', b.dataset.filter === 'all'));
    applyWorkspaceMeta(info);
    await loadPosts();
    setSaveStatus('Saved');
  } catch (err) {
    setSaveStatus(err.message, true);
  }
}

async function loadMeta() {
  try {
    const info = await api('/api/meta');
    applyWorkspaceMeta(info);
  } catch {
    // Non-critical metadata.
  }
}

async function loadPosts(selectSlug = null) {
  const data = await api('/api/posts');
  state.posts = Array.isArray(data.posts) ? data.posts : [];
  renderPostList();

  if (state.posts.length === 0) {
    showEmptyState();
    return;
  }

  let targetSlug = selectSlug;
  if (!targetSlug) {
    try {
      const saved = localStorage.getItem(lastSlugKey());
      if (saved && state.posts.some((p) => p.slug === saved)) {
        targetSlug = saved;
      }
    } catch {}
  }
  if (!targetSlug) {
    targetSlug = state.posts[0].slug;
  }

  await openPost(targetSlug);
}

function showEmptyState() {
  state.currentPost = null;
  els.emptyState.hidden = false;
  els.editorDoc.hidden = true;
  els.postPath.textContent = '';
  document.title = 'typewriter';
  showPreviewMessage('Create a new draft to start writing.');
}

async function openPost(slug) {
  if (state.dirty && state.currentPost && state.currentPost.slug !== slug) {
    await flushSave();
  }

  clearTimeout(state.livePreviewTimer);
  state.livePreviewTimer = null;
  if (state.livePreviewAbort) {
    state.livePreviewAbort.abort();
    state.livePreviewAbort = null;
  }

  const post = await api(`/api/posts/${encodeURIComponent(slug)}`);
  state.currentPost = post;
  state.editVersion++;
  state.dirty = false;
  state.rawYAMLMode = false;

  els.emptyState.hidden = true;
  els.editorDoc.hidden = false;
  els.structuredFM.hidden = false;
  els.rawYAMLWrap.hidden = true;
  els.rawYAMLError.hidden = true;

  populateEditor(post);
  renderPostList();
  setSaveStatus('Saved');

  try {
    localStorage.setItem(lastSlugKey(), post.slug);
  } catch {}

  els.editorScroll.scrollTop = 0;
  await refreshPreview(post.slug, 0);
}

function populateEditor(post) {
  els.fieldTitle.value = post.title || '';
  els.fieldDescription.value = post.description || '';
  els.fieldDate.value = post.date || '';
  els.fieldBody.value = post.body || '';
  els.fieldRawYAML.value = post.rawFrontmatter || '';

  state.draft = Boolean(post.draft);
  state.tags = Array.isArray(post.tags) ? [...post.tags] : [];

  syncStatusToggle();
  renderTagChips();
  updateWordStats();
  autoResizeFallbackAll();

  let relPath;
  if (state.workspaceMode === 'markdown') {
    relPath = `${post.slug}.md`;
  } else {
    relPath = post.isBundle
      ? `${state.contentDir}/${post.slug}/index.md`
      : `${state.contentDir}/${post.slug}.md`;
  }
  els.postPath.textContent = relPath;
  document.title = `${post.title || post.slug} - typewriter`;
}

function renderPostList() {
  const q = state.filterQuery.trim().toLowerCase();
  const filtered = state.posts.filter((p) => {
    if (state.filterStatus === 'draft' && !p.draft) return false;
    if (state.filterStatus === 'published' && p.draft) return false;
    if (!q) return true;
    const hay = `${p.title} ${p.slug} ${(p.tags || []).join(' ')}`.toLowerCase();
    return hay.includes(q);
  });

  els.postList.replaceChildren();
  if (filtered.length === 0) {
    const empty = document.createElement('li');
    empty.style.padding = '16px 10px';
    empty.style.fontSize = '12.5px';
    empty.style.color = 'var(--ink-muted)';
    empty.textContent = state.posts.length === 0 ? 'No posts yet.' : 'No matching posts.';
    els.postList.appendChild(empty);
    return;
  }

  for (const post of filtered) {
    const li = document.createElement('li');
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'post-item';
    if (state.currentPost && state.currentPost.slug === post.slug) {
      btn.classList.add('is-selected');
    }

    const title = document.createElement('span');
    title.className = 'post-item-title';
    title.textContent = post.title || post.slug;

    const meta = document.createElement('span');
    meta.className = 'post-item-meta';

    if (post.draft) {
      const badge = document.createElement('span');
      badge.className = 'draft-badge';
      badge.textContent = 'Draft';
      meta.appendChild(badge);
    }

    const dateSpan = document.createElement('span');
    dateSpan.textContent = post.date || 'No date';
    meta.appendChild(dateSpan);

    if (post.wordCount > 0) {
      const words = document.createElement('span');
      const unit = post.wordCount === 1 ? 'word' : 'words';
      words.textContent = `· ${post.wordCount.toLocaleString()} ${unit}`;
      meta.appendChild(words);
    }

    btn.append(title, meta);
    btn.addEventListener('click', () => {
      openPost(post.slug).catch((err) => setSaveStatus(err.message, true));
    });
    li.appendChild(btn);
    els.postList.appendChild(li);
  }
}

// ---------- Two-speed live preview + calm autosave ----------

function scheduleLivePreview() {
  if (!state.currentPost || state.rawYAMLMode) return;
  if (els.app.classList.contains('focus-mode')) return;

  const intervalMs = 35;
  const elapsed = performance.now() - state.lastLivePreviewAt;

  clearTimeout(state.livePreviewTimer);
  if (elapsed >= intervalMs) {
    runLivePreview();
    return;
  }
  state.livePreviewTimer = setTimeout(() => {
    state.livePreviewTimer = null;
    runLivePreview();
  }, intervalMs - elapsed);
}

let livePreviewSeq = 0;

async function runLivePreview() {
  if (!state.currentPost || state.rawYAMLMode) return;
  if (els.app.classList.contains('focus-mode')) return;

  state.lastLivePreviewAt = performance.now();
  const seq = ++livePreviewSeq;

  if (state.livePreviewAbort) {
    state.livePreviewAbort.abort();
  }
  const controller = new AbortController();
  state.livePreviewAbort = controller;

  const post = state.currentPost;
  const payload = {
    title: els.fieldTitle.value.trim() || post.slug,
    description: els.fieldDescription.value,
    body: els.fieldBody.value,
    urlSlug: post.urlSlug || post.slug,
    isBundle: Boolean(post.isBundle),
  };

  try {
    const res = await fetch('/api/preview/live', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
      signal: controller.signal,
    });
    if (!res.ok) return;
    const data = await res.json();
    if (seq !== livePreviewSeq) return;

    const frameAPI = els.previewFrame.contentWindow?.typewriterPreview;
    if (state.previewReady && frameAPI) {
      frameAPI.patchLive(data);
    }
  } catch (err) {
    if (err?.name === 'AbortError') return;
    if (isNetworkError(err)) setDisconnected(true);
  }
}

function scheduleSave(delayMs = 550) {
  if (!state.currentPost) return;
  state.editVersion++;
  state.dirty = true;

  clearTimeout(state.saveTimer);
  state.saveTimer = setTimeout(() => {
    flushSave();
  }, delayMs);
}

async function flushSave() {
  clearTimeout(state.saveTimer);
  state.saveTimer = null;

  if (!state.currentPost || !state.dirty || state.disconnected) return;

  if (state.saving) {
    state.saveQueued = true;
    return;
  }

  state.saving = true;
  state.dirty = false;
  const savedVersion = state.editVersion;

  // Keep status quiet for fast saves; only show "Saving..." if disk I/O takes >250ms.
  clearTimeout(state.savingStatusTimer);
  state.savingStatusTimer = setTimeout(() => {
    if (state.saving) setSaveStatus('Saving…');
  }, 250);

  const slug = state.currentPost.slug;
  const payload = {
    title: els.fieldTitle.value.trim() || state.currentPost.slug,
    date: els.fieldDate.value,
    draft: state.draft,
    tags: state.tags,
    description: els.fieldDescription.value,
    body: els.fieldBody.value,
    useRawYaml: state.rawYAMLMode,
    rawFrontmatter: els.fieldRawYAML.value,
  };

  let saved = null;
  let buildGen = 0;
  let saveFailed = false;

  try {
    const result = await api(`/api/posts/${encodeURIComponent(slug)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });

    saved = result.post;
    buildGen = result.buildGen || 0;
    state.currentPost = saved;

    if (state.rawYAMLMode) {
      // Keep structured controls in sync after a valid raw YAML edit.
      els.fieldTitle.value = saved.title || '';
      els.fieldDescription.value = saved.description || '';
      els.fieldDate.value = saved.date || '';
      state.draft = Boolean(saved.draft);
      state.tags = Array.isArray(saved.tags) ? [...saved.tags] : [];
      syncStatusToggle();
      renderTagChips();
    }
    els.rawYAMLError.hidden = true;
    document.title = `${saved.title || saved.slug} - typewriter`;

    // Update summary in state; only re-render drawer DOM if the drawer is visible.
    const idx = state.posts.findIndex((p) => p.slug === saved.slug);
    if (idx >= 0) {
      state.posts[idx] = { ...state.posts[idx], ...saved };
      if (els.app.classList.contains('drawer-open')) {
        renderPostList();
      } else {
        state.drawerDirty = true;
      }
    }

    setSaveStatus('Saved');
  } catch (err) {
    // Keep dirty = true so unsaved changes trigger beforeunload and auto-save on reconnect.
    saveFailed = true;
    state.dirty = true;
    if (isNetworkError(err)) {
      setDisconnected(true);
    } else {
      setSaveStatus('Save error', true);
    }
    if (state.rawYAMLMode && !isNetworkError(err)) {
      els.rawYAMLError.textContent = err.message;
      els.rawYAMLError.hidden = false;
    }
  } finally {
    clearTimeout(state.savingStatusTimer);
    state.savingStatusTimer = null;
    state.saving = false;
    if (!saveFailed && !state.disconnected && (state.saveQueued || state.dirty)) {
      state.saveQueued = false;
      if (state.dirty) {
        flushSave();
      }
    } else {
      state.saveQueued = false;
    }
  }

  // Reconcile full preview asynchronously without blocking subsequent saves.
  if (saved && !els.app.classList.contains('focus-mode')) {
    refreshPreview(saved.slug, buildGen, savedVersion);
  }
}

let previewSeq = 0;

async function refreshPreview(slug, afterGen, expectedVersion) {
  const seq = ++previewSeq;
  if (state.fullPreviewAbort) {
    state.fullPreviewAbort.abort();
  }
  const controller = new AbortController();
  state.fullPreviewAbort = controller;

  try {
    const query = afterGen ? `?after=${afterGen}` : '';
    const res = await fetch(`/api/preview/${encodeURIComponent(slug)}${query}`, {
      headers: { 'Content-Type': 'application/json' },
      signal: controller.signal,
    });
    const preview = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(preview.error || `Request failed (${res.status})`);
    }
    if (seq !== previewSeq) return; // Discard stale responses.
    // Never overwrite newer keystrokes with an older Hugo build.
    if (expectedVersion !== undefined && state.editVersion !== expectedVersion) return;

    const payload = { ...preview, theme: getResolvedScheme() };
    if (state.previewReady && els.previewFrame.contentWindow?.typewriterPreview) {
      els.previewFrame.contentWindow.typewriterPreview.apply(payload);
    } else {
      state.pendingPreview = payload;
    }
  } catch (err) {
    if (err?.name === 'AbortError' || seq !== previewSeq) return;
    if (isNetworkError(err)) {
      setDisconnected(true);
      return;
    }
    showPreviewMessage(`Preview unavailable: ${err.message}`);
  }
}

function showPreviewMessage(msg) {
  if (state.previewReady && els.previewFrame.contentWindow?.typewriterPreview) {
    els.previewFrame.contentWindow.typewriterPreview.showMessage(msg, getResolvedScheme());
  }
}

window.addEventListener('message', (event) => {
  if (event.origin !== window.location.origin) return;
  if (event.data?.type === 'typewriter-preview-ready') {
    state.previewReady = true;
    syncPreviewTheme(getResolvedScheme());
    if (state.pendingPreview) {
      els.previewFrame.contentWindow.typewriterPreview.apply(state.pendingPreview);
      state.pendingPreview = null;
    }
  } else if (event.data?.type === 'typewriter-image-resize') {
    applyPreviewImageResize(event.data);
  }
});

// ---------- Sync interactive preview image resize back into Markdown ----------

function parseTagAttrs(attrStr) {
  const attrs = {};
  const re = /([a-zA-Z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"']+))/g;
  let m;
  while ((m = re.exec(attrStr)) !== null) {
    attrs[m[1].toLowerCase()] = m[2] ?? m[3] ?? m[4] ?? '';
  }
  return attrs;
}

function findImageTokens(body) {
  const tokens = [];
  const lines = body.split('\n');
  let offset = 0;
  let inFence = false;
  let fenceChar = '';

  const tokenRE = /(\{\{<\s*figure\s+([^>]+?)\s*>\}\})|(<figure\b([^>]*)>\s*<img\b([^>]*?)\/?\s*>\s*<\/figure>)|(<img\b([^>]*?)\/?\s*>)|(!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\))/gi;

  for (const line of lines) {
    const trimmed = line.trim();
    if (trimmed.startsWith('```') || trimmed.startsWith('~~~')) {
      const ch = trimmed[0];
      if (!inFence) {
        inFence = true;
        fenceChar = ch;
      } else if (ch === fenceChar) {
        inFence = false;
      }
      offset += line.length + 1;
      continue;
    }

    if (!inFence) {
      tokenRE.lastIndex = 0;
      let m;
      while ((m = tokenRE.exec(line)) !== null) {
        const start = offset + m.index;
        const end = start + m[0].length;
        if (m[1]) {
          const attrs = parseTagAttrs(m[2]);
          if (attrs.src) {
            tokens.push({ kind: 'figure', start, end, src: attrs.src, alt: attrs.alt || '', attrs });
          }
        } else if (m[3]) {
          const attrs = parseTagAttrs(m[5]);
          if (attrs.src) {
            tokens.push({ kind: 'html-figure', start, end, src: attrs.src, alt: attrs.alt || '', attrs });
          }
        } else if (m[6]) {
          const attrs = parseTagAttrs(m[7]);
          if (attrs.src) {
            tokens.push({ kind: 'html-img', start, end, src: attrs.src, alt: attrs.alt || '', attrs });
          }
        } else if (m[8]) {
          const attrs = {};
          if (m[11]) attrs.title = m[11];
          tokens.push({ kind: 'markdown', start, end, src: m[10], alt: m[9] || '', attrs });
        }
      }
    }

    offset += line.length + 1;
  }

  return tokens;
}

function normaliseCompareSrc(raw) {
  let s = (raw || '').trim();
  s = s.split('#')[0].split('?')[0];
  if (s.startsWith('/site/')) s = s.slice('/site'.length);
  return s.replace(/^\.\//, '');
}

function escapeAttr(val) {
  return String(val).replace(/&/g, '&amp;').replace(/"/g, '&quot;');
}

function formatResizedImageToken(token, width, align) {
  const src = token.src;
  const alt = token.alt || '';
  const extraAttrs = { ...token.attrs };
  delete extraAttrs.src;
  delete extraAttrs.alt;
  delete extraAttrs.width;
  delete extraAttrs.height;
  delete extraAttrs.align;
  delete extraAttrs.loading;

  const hasExtras = Object.keys(extraAttrs).length > 0;
  const isCentered = align === 'center';

  // Restore plain Markdown syntax when reset to Full width + Left align with no extras.
  if (!width && !isCentered && !hasExtras) {
    return `![${alt}](${src})`;
  }

  if (state.workspaceMode === 'hugo') {
    const parts = [`src="${escapeAttr(src)}"`];
    if (alt) parts.push(`alt="${escapeAttr(alt)}"`);
    if (width) parts.push(`width="${width}"`);
    if (isCentered) parts.push('align="center"');
    for (const [k, v] of Object.entries(extraAttrs)) {
      if (v !== '') parts.push(`${k}="${escapeAttr(v)}"`);
    }
    return `{{< figure ${parts.join(' ')} >}}`;
  }

  // Markdown journal mode uses standard HTML <img> (wrapped in <figure> when centred).
  const imgParts = [`src="${escapeAttr(src)}"`];
  if (alt) imgParts.push(`alt="${escapeAttr(alt)}"`);
  if (width) imgParts.push(`width="${width}"`);
  for (const [k, v] of Object.entries(extraAttrs)) {
    if (v !== '') imgParts.push(`${k}="${escapeAttr(v)}"`);
  }
  const imgTag = `<img ${imgParts.join(' ')}>`;
  if (isCentered) {
    return `<figure class="align-center">${imgTag}</figure>`;
  }
  return imgTag;
}

function applyPreviewImageResize({ imageIndex, src, width, align }) {
  if (!state.currentPost) return;
  const ta = els.fieldBody;
  const tokens = findImageTokens(ta.value);
  if (tokens.length === 0) return;

  const targetSrc = normaliseCompareSrc(src);
  let target = tokens[imageIndex];
  if (!target || !targetSrc.endsWith(normaliseCompareSrc(target.src))) {
    target = tokens.find((t) => targetSrc.endsWith(normaliseCompareSrc(t.src))) || tokens[imageIndex];
  }
  if (!target) return;

  const replacement = formatResizedImageToken(target, width, align);
  if (ta.value.slice(target.start, target.end) === replacement) return;

  ta.setRangeText(replacement, target.start, target.end, 'preserve');
  ta.dispatchEvent(new Event('input', { bubbles: true }));
}

function setSaveStatus(text, isError = false) {
  els.saveStatus.textContent = text;
  els.saveStatus.classList.toggle('is-error', isError);
}

// ---------- Frontmatter controls ----------

function syncStatusToggle() {
  els.statusDraft.classList.toggle('is-active', state.draft);
  els.statusPublished.classList.toggle('is-active', !state.draft);
  els.statusDraft.setAttribute('aria-pressed', String(state.draft));
  els.statusPublished.setAttribute('aria-pressed', String(!state.draft));
}

function renderTagChips() {
  els.tagChips.replaceChildren();
  state.tags.forEach((tag, index) => {
    const chip = document.createElement('span');
    chip.className = 'tag-chip';

    const label = document.createElement('span');
    label.textContent = tag;

    const removeBtn = document.createElement('button');
    removeBtn.type = 'button';
    removeBtn.textContent = '×';
    removeBtn.setAttribute('aria-label', `Remove tag ${tag}`);
    removeBtn.addEventListener('click', () => {
      state.tags.splice(index, 1);
      renderTagChips();
      scheduleSave(80);
    });

    chip.append(label, removeBtn);
    els.tagChips.appendChild(chip);
  });
}

function addTagFromInput() {
  const raw = els.tagInput.value.trim().replace(/,+$/, '').trim();
  if (!raw) return;
  if (!state.tags.includes(raw)) {
    state.tags.push(raw);
    renderTagChips();
    scheduleSave(80);
  }
  els.tagInput.value = '';
}

function toggleRawYAML(force) {
  if (!state.currentPost) return;
  const next = typeof force === 'boolean' ? force : !state.rawYAMLMode;
  state.rawYAMLMode = next;
  els.structuredFM.hidden = next;
  els.rawYAMLWrap.hidden = !next;
  els.rawYAMLError.hidden = true;
  if (next) {
    els.fieldRawYAML.value = state.currentPost.rawFrontmatter || '';
    autoResizeFallback(els.fieldRawYAML);
    els.fieldRawYAML.focus();
  } else {
    els.fieldTitle.focus();
  }
}

// ---------- Word count & reading time ----------

function updateWordStats() {
  const text = els.fieldBody.value.trim();
  const words = text ? text.split(/\s+/).length : 0;
  if (words === 0) {
    els.wordStats.textContent = '0 words';
    return;
  }
  const mins = Math.max(1, Math.ceil(words / 200));
  els.wordStats.textContent = `${words.toLocaleString()} ${words === 1 ? 'word' : 'words'} · ${mins} min read`;
}

// ---------- Quiet typing chrome fade & Typewriter scroll ----------

function markTypingActive() {
  els.app.classList.add('is-typing');
  clearTimeout(state.typingTimer);
  state.typingTimer = setTimeout(() => {
    els.app.classList.remove('is-typing');
  }, 1600);
}

const caretMirror = document.createElement('div');
caretMirror.setAttribute('aria-hidden', 'true');
caretMirror.style.cssText = 'position:fixed;top:-9999px;left:-9999px;visibility:hidden;white-space:pre-wrap;word-wrap:break-word;pointer-events:none;';
document.body.appendChild(caretMirror);

function centerActiveLine() {
  if (!els.app.classList.contains('typewriter-mode')) return;
  const ta = els.fieldBody;
  if (document.activeElement !== ta) return;

  const cs = getComputedStyle(ta);
  caretMirror.style.width = `${ta.clientWidth}px`;
  caretMirror.style.font = cs.font;
  caretMirror.style.lineHeight = cs.lineHeight;
  caretMirror.style.letterSpacing = cs.letterSpacing;
  caretMirror.style.padding = cs.padding;

  const beforeCaret = ta.value.slice(0, ta.selectionStart);
  caretMirror.textContent = beforeCaret;
  const marker = document.createElement('span');
  marker.textContent = '\u200b';
  caretMirror.appendChild(marker);

  const caretOffsetInTextarea = marker.offsetTop;
  const container = els.editorScroll;
  const targetScrollTop = ta.offsetTop + caretOffsetInTextarea - container.clientHeight * 0.45;
  container.scrollTo({ top: Math.max(0, targetScrollTop), behavior: 'smooth' });
}

// ---------- Fallback textarea auto-resize (for browsers without field-sizing: content) ----------

const supportsFieldSizing = CSS.supports('field-sizing', 'content');

function autoResizeFallback(el) {
  if (supportsFieldSizing || !el) return;
  el.style.height = 'auto';
  el.style.height = `${el.scrollHeight}px`;
}

function autoResizeFallbackAll() {
  if (supportsFieldSizing) return;
  autoResizeFallback(els.fieldTitle);
  autoResizeFallback(els.fieldDescription);
  autoResizeFallback(els.fieldBody);
}

// ---------- Markdown formatting helpers ----------

function applyFormat(kind) {
  const ta = els.fieldBody;
  ta.focus();
  const start = ta.selectionStart;
  const end = ta.selectionEnd;
  const selected = ta.value.slice(start, end);

  const replace = (text, selStartOffset, selEndOffset) => {
    // Use setRangeText to preserve native textarea behavior cleanly.
    ta.setRangeText(text, start, end, 'select');
    ta.setSelectionRange(start + selStartOffset, start + selEndOffset);
    ta.dispatchEvent(new Event('input', { bubbles: true }));
  };

  switch (kind) {
    case 'bold': {
      const inner = selected || 'bold text';
      replace(`**${inner}**`, 2, 2 + inner.length);
      break;
    }
    case 'italic': {
      const inner = selected || 'italic text';
      replace(`*${inner}*`, 1, 1 + inner.length);
      break;
    }
    case 'code': {
      const inner = selected || 'code';
      replace(`\`${inner}\``, 1, 1 + inner.length);
      break;
    }
    case 'link': {
      const label = selected || 'link text';
      const url = 'https://';
      replace(`[${label}](${url})`, label.length + 3, label.length + 3 + url.length);
      break;
    }
    case 'h2':
      prefixCurrentLine(ta, '## ');
      break;
    case 'h3':
      prefixCurrentLine(ta, '### ');
      break;
    case 'quote':
      prefixCurrentLine(ta, '> ');
      break;
    case 'list':
      prefixCurrentLine(ta, '- ');
      break;
    case 'image':
      els.imageFileInput.click();
      break;
  }
}

// ---------- Image upload (drag & drop, clipboard paste, picker) ----------

const MIME_TO_EXT = {
  'image/png': '.png',
  'image/jpeg': '.jpg',
  'image/jpg': '.jpg',
  'image/gif': '.gif',
  'image/webp': '.webp',
  'image/svg+xml': '.svg',
  'image/avif': '.avif',
};

const IMAGE_EXT_RE = /\.(png|jpe?g|gif|webp|svg|avif)$/i;

function isImageFile(file) {
  if (!file) return false;
  if (file.type && file.type.startsWith('image/')) return true;
  return Boolean(file.name && IMAGE_EXT_RE.test(file.name));
}

function normaliseUploadFilename(file, index) {
  const extFromMime = MIME_TO_EXT[file.type] || '.png';
  const rawName = (file.name || '').trim();
  if (!rawName) {
    return `screenshot-${Date.now()}-${index + 1}${extFromMime}`;
  }
  if (IMAGE_EXT_RE.test(rawName)) {
    return rawName;
  }
  return `${rawName}${extFromMime}`;
}

function extractClipboardImages(clipboardData) {
  if (!clipboardData) return [];
  const found = [];

  if (clipboardData.items && clipboardData.items.length > 0) {
    for (const item of Array.from(clipboardData.items)) {
      if (item.kind === 'file' && item.type && item.type.startsWith('image/')) {
        const file = item.getAsFile();
        if (file) found.push(file);
      }
    }
  }

  if (found.length === 0 && clipboardData.files && clipboardData.files.length > 0) {
    for (const file of Array.from(clipboardData.files)) {
      if (isImageFile(file)) found.push(file);
    }
  }

  return found;
}

async function uploadAndInsertImages(files) {
  if (!state.currentPost) {
    setSaveStatus('Create or open a post first', true);
    return;
  }
  const images = Array.from(files || []).filter(isImageFile);
  if (images.length === 0) return;

  setSaveStatus('Uploading image…');
  const snippets = [];
  let lastBuildGen = 0;

  for (let i = 0; i < images.length; i++) {
    const file = images[i];
    const form = new FormData();
    const filename = normaliseUploadFilename(file, i);
    form.append('file', file, filename);

    try {
      const res = await fetch(`/api/posts/${encodeURIComponent(state.currentPost.slug)}/assets`, {
        method: 'POST',
        body: form,
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || `Upload failed (${res.status})`);
      }
      const alt = filename.replace(/\.[^.]+$/, '').replace(/[-_]+/g, ' ').trim() || 'image';
      snippets.push(`![${alt}](${data.asset.markdownUrl})`);
      lastBuildGen = data.buildGen || lastBuildGen;
    } catch (err) {
      setSaveStatus(err.message, true);
      return;
    }
  }

  if (snippets.length === 0) return;

  const ta = els.fieldBody;
  ta.focus();
  const start = ta.selectionStart;
  const end = ta.selectionEnd;
  const before = ta.value.slice(0, start);
  const needsLeadingNewline = before.length > 0 && !before.endsWith('\n');
  const insertion = `${needsLeadingNewline ? '\n\n' : ''}${snippets.join('\n\n')}\n`;

  ta.setRangeText(insertion, start, end, 'end');
  ta.dispatchEvent(new Event('input', { bubbles: true }));
  await flushSave();
  if (lastBuildGen && state.currentPost) {
    refreshPreview(state.currentPost.slug, lastBuildGen, state.editVersion);
  }
}

function prefixCurrentLine(ta, prefix) {
  const start = ta.selectionStart;
  const lineStart = ta.value.lastIndexOf('\n', start - 1) + 1;
  const lineRest = ta.value.slice(lineStart);
  if (lineRest.startsWith(prefix)) {
    ta.setRangeText('', lineStart, lineStart + prefix.length, 'end');
    ta.setSelectionRange(Math.max(lineStart, start - prefix.length), Math.max(lineStart, start - prefix.length));
  } else {
    ta.setRangeText(prefix, lineStart, lineStart, 'end');
    ta.setSelectionRange(start + prefix.length, start + prefix.length);
  }
  ta.dispatchEvent(new Event('input', { bubbles: true }));
}

function handleBodyKeydown(e) {
  const ta = els.fieldBody;
  const mod = e.metaKey || e.ctrlKey;

  if (mod && !e.shiftKey && !e.altKey) {
    const key = e.key.toLowerCase();
    if (key === 'b') { e.preventDefault(); applyFormat('bold'); return; }
    if (key === 'i') { e.preventDefault(); applyFormat('italic'); return; }
    if (key === 'k') { e.preventDefault(); applyFormat('link'); return; }
    if (key === 'e') { e.preventDefault(); applyFormat('code'); return; }
  }

  // Tab inserts 2 spaces instead of leaving the editor.
  if (e.key === 'Tab') {
    e.preventDefault();
    const start = ta.selectionStart;
    const end = ta.selectionEnd;
    if (e.shiftKey) {
      const lineStart = ta.value.lastIndexOf('\n', start - 1) + 1;
      if (ta.value.slice(lineStart, lineStart + 2) === '  ') {
        ta.setRangeText('', lineStart, lineStart + 2, 'end');
        ta.setSelectionRange(Math.max(lineStart, start - 2), Math.max(lineStart, end - 2));
        ta.dispatchEvent(new Event('input', { bubbles: true }));
      }
    } else {
      ta.setRangeText('  ', start, end, 'end');
      ta.dispatchEvent(new Event('input', { bubbles: true }));
    }
    return;
  }

  // Smart Markdown list & blockquote continuation on Enter.
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing && ta.selectionStart === ta.selectionEnd) {
    const pos = ta.selectionStart;
    const lineStart = ta.value.lastIndexOf('\n', pos - 1) + 1;
    const line = ta.value.slice(lineStart, pos);

    const match = line.match(/^(\s*)([-*+]\s+|(\d+)\.\s+|>\s+)(.*)$/);
    if (match) {
      e.preventDefault();
      const [, indent, marker, numStr, rest] = match;
      if (rest.trim() === '') {
        // Empty list/quote item: exit the list cleanly.
        ta.setRangeText('', lineStart, pos, 'end');
      } else {
        const nextMarker = numStr ? `${Number(numStr) + 1}. ` : marker;
        ta.setRangeText(`\n${indent}${nextMarker}`, pos, pos, 'end');
      }
      ta.dispatchEvent(new Event('input', { bubbles: true }));
    }
  }
}

// ---------- UI toggles & split divider ----------

function toggleDrawer(force) {
  const open = typeof force === 'boolean' ? force : !els.app.classList.contains('drawer-open');
  els.app.classList.toggle('drawer-open', open);
  els.btnDrawer.setAttribute('aria-expanded', String(open));
  if (open && state.drawerDirty) {
    state.drawerDirty = false;
    renderPostList();
  }
}

function toggleFocusMode(force) {
  const active = typeof force === 'boolean' ? force : !els.app.classList.contains('focus-mode');
  els.app.classList.toggle('focus-mode', active);
  els.btnFocus.setAttribute('aria-pressed', String(active));
  try { localStorage.setItem(STORAGE.focusMode, active ? '1' : '0'); } catch {}
  if (!active && state.currentPost) {
    runLivePreview();
  }
}

function toggleTypewriterMode(force) {
  const active = typeof force === 'boolean' ? force : !els.app.classList.contains('typewriter-mode');
  els.app.classList.toggle('typewriter-mode', active);
  els.btnTypewriter.setAttribute('aria-pressed', String(active));
  try { localStorage.setItem(STORAGE.typewriterMode, active ? '1' : '0'); } catch {}
  if (active) centerActiveLine();
}

function initSplitResize() {
  try {
    const saved = Number(localStorage.getItem(STORAGE.splitRatio));
    if (saved >= 28 && saved <= 72) {
      document.documentElement.style.setProperty('--editor-ratio', `${saved}%`);
    }
  } catch {}

  let dragging = false;
  els.splitDivider.addEventListener('pointerdown', (e) => {
    dragging = true;
    els.app.classList.add('is-resizing');
    els.splitDivider.setPointerCapture(e.pointerId);
  });

  els.splitDivider.addEventListener('pointermove', (e) => {
    if (!dragging) return;
    const splitRect = els.splitDivider.parentElement.getBoundingClientRect();
    const pct = ((e.clientX - splitRect.left) / splitRect.width) * 100;
    const clamped = Math.min(72, Math.max(28, pct));
    document.documentElement.style.setProperty('--editor-ratio', `${clamped.toFixed(1)}%`);
    try { localStorage.setItem(STORAGE.splitRatio, clamped.toFixed(1)); } catch {}
  });

  const endDrag = () => {
    if (!dragging) return;
    dragging = false;
    els.app.classList.remove('is-resizing');
  };
  els.splitDivider.addEventListener('pointerup', endDrag);
  els.splitDivider.addEventListener('pointercancel', endDrag);
}

// ---------- Native dialogs: New post & Delete post ----------

function slugifyPreview(title) {
  const slug = title
    .toLowerCase()
    .trim()
    .replace(/['’]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'untitled';
}

function todayISO() {
  const now = new Date();
  const pad = (n) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
}

function updateNewPostSlugPreview() {
  const raw = els.newPostInput.value.trim();
  if (state.workspaceMode === 'markdown') {
    const today = todayISO();
    const filename = raw ? `${today}-${slugifyPreview(raw)}.md` : `${today}.md`;
    els.newPostSlugPreview.textContent = filename;
    return;
  }
  els.newPostSlugPreview.textContent = `${state.contentDir}/${slugifyPreview(raw)}.md`;
}

function openNewPostDialog() {
  const isMarkdown = state.workspaceMode === 'markdown';
  els.newPostTitleHeading.textContent = isMarkdown ? 'New journal entry' : 'New draft';
  els.newPostInput.placeholder = isMarkdown ? "Optional title (blank uses today's date)" : 'e.g. Notes on Go';
  els.newPostInput.required = !isMarkdown;
  els.newPostSubmitBtn.textContent = isMarkdown ? 'Create entry' : 'Create draft';
  els.newPostInput.value = '';
  updateNewPostSlugPreview();
  els.newPostDialog.showModal();
}

function openDeletePostDialog() {
  if (!state.currentPost) return;
  const label = state.currentPost.title || state.currentPost.slug;
  els.deletePostMessage.textContent = `"${label}" will be removed from disk. This cannot be undone.`;
  els.deletePostDialog.showModal();
}

// Light-dismiss fallback for browsers without native <dialog closedby="any"> (e.g. Safari).
if (!('closedBy' in HTMLDialogElement.prototype)) {
  const outside = (e, dialog) => {
    const r = dialog.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };
  for (const dialog of document.querySelectorAll('dialog[closedby="any"]')) {
    let pressedOutside = false;
    dialog.addEventListener('pointerdown', (e) => { pressedOutside = outside(e, dialog); });
    dialog.addEventListener('pointerup', (e) => { if (pressedOutside && outside(e, dialog)) dialog.close(); });
  }
}

// ---------- Event wiring ----------

els.btnDrawer.addEventListener('click', () => toggleDrawer());
els.btnFocus.addEventListener('click', () => toggleFocusMode());
els.btnTypewriter.addEventListener('click', () => toggleTypewriterMode());
els.btnTheme.addEventListener('click', () => toggleColorScheme());
els.btnRetryConnect.addEventListener('click', () => checkServerHealth());
els.btnCopyDraft.addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(els.fieldBody.value);
    const prev = els.btnCopyDraft.textContent;
    els.btnCopyDraft.textContent = 'Copied!';
    setTimeout(() => { els.btnCopyDraft.textContent = prev; }, 1600);
  } catch {
    els.fieldBody.select();
  }
});
els.btnNewPost.addEventListener('click', openNewPostDialog);
els.btnEmptyNew.addEventListener('click', openNewPostDialog);
els.btnDeletePost.addEventListener('click', openDeletePostDialog);
els.btnRawYAML.addEventListener('click', () => toggleRawYAML(true));
els.btnStructuredYAML.addEventListener('click', () => toggleRawYAML(false));

els.drawerSearch.addEventListener('input', (e) => {
  state.filterQuery = e.target.value;
  renderPostList();
});

els.drawerFilters.forEach((btn) => {
  btn.addEventListener('click', () => {
    state.filterStatus = btn.dataset.filter;
    els.drawerFilters.forEach((b) => b.classList.toggle('is-active', b === btn));
    renderPostList();
  });
});

els.statusDraft.addEventListener('click', () => {
  if (state.draft) return;
  state.draft = true;
  syncStatusToggle();
  scheduleSave(60);
});

els.statusPublished.addEventListener('click', () => {
  if (!state.draft) return;
  state.draft = false;
  syncStatusToggle();
  scheduleSave(60);
});

els.tagInput.addEventListener('keydown', (e) => {
  if (e.isComposing) return;
  if (e.key === 'Enter' || e.key === ',') {
    e.preventDefault();
    addTagFromInput();
  } else if (e.key === 'Backspace' && els.tagInput.value === '' && state.tags.length > 0) {
    state.tags.pop();
    renderTagChips();
    scheduleSave(80);
  }
});

els.tagInput.addEventListener('blur', addTagFromInput);

els.fieldTitle.addEventListener('input', () => {
  autoResizeFallback(els.fieldTitle);
  scheduleLivePreview();
  scheduleSave(550);
});
els.fieldTitle.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.isComposing) {
    e.preventDefault();
    els.fieldDescription.focus();
  }
});

els.fieldDescription.addEventListener('input', () => {
  autoResizeFallback(els.fieldDescription);
  scheduleLivePreview();
  scheduleSave(550);
});
els.fieldDescription.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.isComposing) {
    e.preventDefault();
    els.fieldBody.focus();
  }
});

els.fieldDate.addEventListener('change', () => scheduleSave(80));

els.fieldRawYAML.addEventListener('input', () => {
  autoResizeFallback(els.fieldRawYAML);
  scheduleSave(400);
});

function scheduleInputVisuals() {
  if (state.inputFrame !== null) return;
  state.inputFrame = requestAnimationFrame(() => {
    state.inputFrame = null;
    autoResizeFallback(els.fieldBody);
    updateWordStats();
    centerActiveLine();
  });
}

els.fieldBody.addEventListener('input', () => {
  markTypingActive();
  scheduleInputVisuals();
  scheduleLivePreview();
  scheduleSave(550);
});

els.fieldBody.addEventListener('keydown', handleBodyKeydown);
els.fieldBody.addEventListener('keyup', (e) => {
  if (e.key.startsWith('Arrow')) centerActiveLine();
});

els.formatButtons.forEach((btn) => {
  btn.addEventListener('click', () => applyFormat(btn.dataset.fmt));
});

els.imageFileInput.addEventListener('change', (e) => {
  if (e.target.files?.length) {
    uploadAndInsertImages(e.target.files);
    e.target.value = '';
  }
});

// Paste screenshots or copied images anywhere in the writing room.
document.addEventListener('paste', (e) => {
  if (els.newPostDialog.open || els.deletePostDialog.open) return;
  const images = extractClipboardImages(e.clipboardData);
  if (images.length === 0) return;
  e.preventDefault();
  uploadAndInsertImages(images);
});

// Drag-and-drop image files anywhere onto the editor pane.
let dragDepth = 0;
els.editorPane.addEventListener('dragenter', (e) => {
  if (!e.dataTransfer?.types?.includes('Files')) return;
  e.preventDefault();
  dragDepth++;
  els.editorPane.classList.add('is-dragover');
});
els.editorPane.addEventListener('dragover', (e) => {
  if (!e.dataTransfer?.types?.includes('Files')) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = 'copy';
});
els.editorPane.addEventListener('dragleave', () => {
  if (dragDepth > 0) dragDepth--;
  if (dragDepth === 0) els.editorPane.classList.remove('is-dragover');
});
els.editorPane.addEventListener('drop', (e) => {
  e.preventDefault();
  dragDepth = 0;
  els.editorPane.classList.remove('is-dragover');
  if (e.dataTransfer?.files?.length) {
    uploadAndInsertImages(e.dataTransfer.files);
  }
});

els.newPostInput.addEventListener('input', updateNewPostSlugPreview);

document.getElementById('btn-cancel-new').addEventListener('click', () => {
  els.newPostDialog.close('cancel');
});

els.newPostDialog.addEventListener('close', async () => {
  const action = els.newPostDialog.returnValue;
  els.newPostDialog.returnValue = '';
  if (action !== 'create') return;

  const rawTitle = els.newPostInput.value.trim();
  const title = rawTitle || (state.workspaceMode === 'markdown' ? '' : 'Untitled');
  try {
    const result = await api('/api/posts', {
      method: 'POST',
      body: JSON.stringify({ title }),
    });
    await loadPosts(result.post.slug);
    toggleDrawer(false);
    els.fieldBody.focus();
    // If seeded from a template (e.g. "yesterday - \ntoday - \n"), place cursor
    // at the end of the first line so typing starts immediately.
    const body = els.fieldBody.value;
    if (body) {
      const firstBreak = body.indexOf('\n');
      const pos = firstBreak >= 0 ? firstBreak : body.length;
      els.fieldBody.setSelectionRange(pos, pos);
    }
  } catch (err) {
    setSaveStatus(err.message, true);
  }
});

els.deletePostDialog.addEventListener('close', async () => {
  const action = els.deletePostDialog.returnValue;
  els.deletePostDialog.returnValue = '';
  if (action !== 'delete' || !state.currentPost) return;

  const slug = state.currentPost.slug;
  try {
    await api(`/api/posts/${encodeURIComponent(slug)}`, { method: 'DELETE' });
    state.dirty = false;
    await loadPosts();
  } catch (err) {
    setSaveStatus(err.message, true);
  }
});

// Global shortcuts
window.addEventListener('keydown', (e) => {
  const mod = e.metaKey || e.ctrlKey;
  if (!mod) return;

  if (e.key === '\\' && !e.shiftKey) {
    e.preventDefault();
    toggleDrawer();
  } else if (e.key.toLowerCase() === 'p' && e.shiftKey) {
    e.preventDefault();
    toggleFocusMode();
  } else if (e.key.toLowerCase() === 't' && e.shiftKey) {
    e.preventDefault();
    toggleTypewriterMode();
  } else if (e.key.toLowerCase() === 'm' && e.shiftKey) {
    e.preventDefault();
    toggleRawYAML();
  } else if (e.key.toLowerCase() === 'd' && e.shiftKey) {
    e.preventDefault();
    toggleColorScheme();
  } else if (e.key.toLowerCase() === 's' && !e.shiftKey) {
    e.preventDefault();
    flushSave();
  }
});

window.addEventListener('beforeunload', (e) => {
  if (state.dirty || state.saving) {
    e.preventDefault();
    e.returnValue = '';
  }
});

function adaptPlatformShortcutLabels() {
  const isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent || '');
  if (isMac) return;

  const replaceSymbols = (s) => s
    .replace(/⌘\s*⇧\s*/g, 'Ctrl+Shift+')
    .replace(/⌘\s*/g, 'Ctrl+');

  for (const el of document.querySelectorAll('[title]')) {
    const t = el.getAttribute('title');
    if (t && t.includes('⌘')) {
      el.setAttribute('title', replaceSymbols(t));
    }
  }
  for (const el of document.querySelectorAll('kbd, #btn-structured-yaml, .guide-list dd')) {
    if (el.textContent && el.textContent.includes('⌘')) {
      el.textContent = replaceSymbols(el.textContent);
    }
  }
}

// ---------- Boot ----------

(async function init() {
  adaptPlatformShortcutLabels();
  try {
    if (localStorage.getItem(STORAGE.focusMode) === '1') toggleFocusMode(true);
    if (localStorage.getItem(STORAGE.typewriterMode) === '1') toggleTypewriterMode(true);
  } catch {}

  initSplitResize();
  applyColorScheme(getStoredScheme());

  await loadMeta();
  try {
    await loadPosts();
  } catch (err) {
    if (!isNetworkError(err)) {
      setSaveStatus(err.message, true);
    }
  }
  scheduleHealthCheck(4000);
})();
