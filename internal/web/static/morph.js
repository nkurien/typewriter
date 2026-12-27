// Lightweight zero-dependency DOM morpher for zero-flicker live previews.
// Patches an existing DOM subtree to match new HTML in place, preserving
// scroll position, unchanged <img> elements, and <details> open states.

export function morphChildren(targetEl, nextHTML) {
  const template = targetEl.ownerDocument.createElement('template');
  template.innerHTML = nextHTML;
  patchChildren(targetEl, template.content);
}

function patchChildren(oldParent, newParent) {
  const oldNodes = Array.from(oldParent.childNodes);
  const newNodes = Array.from(newParent.childNodes);

  // Build lookup of keyed elements (by id) in the existing subtree so headings
  // or sections shifted by an insertion are reused instead of recreated.
  const oldById = new Map();
  for (const node of oldNodes) {
    if (node.nodeType === Node.ELEMENT_NODE && node.id) {
      oldById.set(node.id, node);
    }
  }

  let oldIdx = 0;
  for (let newIdx = 0; newIdx < newNodes.length; newIdx++) {
    const newNode = newNodes[newIdx];
    let oldNode = oldParent.childNodes[oldIdx];

    // If newNode has an id that exists later in oldParent, reuse that node.
    if (newNode.nodeType === Node.ELEMENT_NODE && newNode.id) {
      const keyed = oldById.get(newNode.id);
      if (keyed && keyed !== oldNode && keyed.parentNode === oldParent && keyed.tagName === newNode.tagName) {
        oldParent.insertBefore(keyed, oldNode || null);
        oldNode = keyed;
      }
    }

    if (!oldNode) {
      oldParent.appendChild(targetImport(oldParent.ownerDocument, newNode));
      oldIdx++;
      continue;
    }

    if (canPatch(oldNode, newNode)) {
      patchNode(oldNode, newNode);
      oldIdx++;
    } else {
      // Look one ahead in oldParent in case a single node was removed.
      const nextOld = oldNode.nextSibling;
      if (nextOld && canPatch(nextOld, newNode)) {
        oldParent.removeChild(oldNode);
        patchNode(nextOld, newNode);
        oldIdx++;
      } else {
        const imported = targetImport(oldParent.ownerDocument, newNode);
        oldParent.insertBefore(imported, oldNode);
        oldIdx++;
      }
    }
  }

  // Remove any leftover trailing nodes from oldParent.
  while (oldParent.childNodes.length > newNodes.length) {
    oldParent.removeChild(oldParent.lastChild);
  }
}

function canPatch(oldNode, newNode) {
  if (oldNode.nodeType !== newNode.nodeType) return false;
  if (oldNode.nodeType === Node.ELEMENT_NODE) {
    return oldNode.tagName === newNode.tagName;
  }
  return true;
}

function patchNode(oldNode, newNode) {
  if (oldNode.nodeType === Node.TEXT_NODE || oldNode.nodeType === Node.COMMENT_NODE) {
    if (oldNode.nodeValue !== newNode.nodeValue) {
      oldNode.nodeValue = newNode.nodeValue;
    }
    return;
  }

  if (oldNode.nodeType !== Node.ELEMENT_NODE) {
    return;
  }

  // Sync attributes while leaving untouched attributes (such as <details open>
  // toggled by the reader, unless explicitly present in newNode) gentle.
  const preserveOpen = oldNode.tagName === 'DETAILS' && oldNode.hasAttribute('open') && !newNode.hasAttribute('open');

  for (const attr of Array.from(oldNode.attributes)) {
    if (preserveOpen && attr.name === 'open') continue;
    if (!newNode.hasAttribute(attr.name)) {
      oldNode.removeAttribute(attr.name);
    }
  }

  for (const attr of Array.from(newNode.attributes)) {
    if (oldNode.getAttribute(attr.name) !== attr.value) {
      oldNode.setAttribute(attr.name, attr.value);
    }
  }

  patchChildren(oldNode, newNode);
}

function targetImport(doc, node) {
  return doc.importNode(node, true);
}
