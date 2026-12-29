// ── State ──────────────────────────────────────────────────────────────────
let mode            = 'visual';  // 'visual' | 'raw'
let slugManuallySet = KUTBLOG_EDITOR.isNew ? false : true;
window.KUTPOD_INSTANCE_URL = KUTBLOG_EDITOR.kutpodUrl;

const rawEditor    = document.getElementById('raw-editor');
const contentInput = document.getElementById('content-input');
const fmtInput     = document.getElementById('content-format-input');
const titleInput   = document.getElementById('post-title');
const slugInput    = document.getElementById('custom-slug');
const htmlToolbar  = document.getElementById('html-toolbar');

// ═══════════════════════════════════════════════════════════════════════════
// WRITING DESK ENHANCEMENTS (QUIREINK INSPIRED)
// ═══════════════════════════════════════════════════════════════════════════

// ═══════════════════════════════════════════════════════════════════════════
// WRITING DESK & PROSEMIRROR INITIALIZATION (QUIREINK ENGINE)
// ═══════════════════════════════════════════════════════════════════════════

(function initWritingDesk() {
  const pmMount = document.getElementById('prosemirror-mount');
  const fallbackEditor = document.getElementById('editor');
  const rawEditor = document.getElementById('raw-editor');
  const markdownEditor = document.getElementById('markdown-editor');
  const contentInput = document.getElementById('content-input');
  const fmtInput = document.getElementById('content-format-input');
  const postTitle = document.getElementById('post-title');
  const bubbleMenu = document.getElementById('bubble-menu');
  const imageBubbleMenu = document.getElementById('image-bubble-menu');
  const slashMenu = document.getElementById('slash-menu');

  function hideImageBubble() {
    if (imageBubbleMenu) {
      imageBubbleMenu.classList.remove('is-active');
      imageBubbleMenu.style.setProperty('display', 'none', 'important');
    }
  }
  function showImageBubble() {
    if (imageBubbleMenu) {
      imageBubbleMenu.classList.add('is-active');
      imageBubbleMenu.style.setProperty('display', 'inline-flex', 'important');
    }
  }
  window.hideImageBubble = hideImageBubble;
  window.showImageBubble = showImageBubble;
  const findBar = document.getElementById('find-replace-bar');
  const deskMetrics = document.getElementById('desk-metrics');
  const publishBtn = document.getElementById('publish-btn');
  const deskStatusPill = document.getElementById('desk-status-pill');

  let isDirty = false;
  let initialFormat = KUTBLOG_EDITOR.contentFormat;
  let originalHtml = KUTBLOG_EDITOR.initialHtml;
  let originalMarkdown = KUTBLOG_EDITOR.initialMarkdown;
  window.currentEditorMode = initialFormat === 'markdown' ? 'markdown' : 'wysiwyg';
  let mode = window.currentEditorMode;

  // 1. UPDATE METRICS (Words & Reading Time)
  function updateMetrics(text) {
    if (!deskMetrics) return;
    const words = (text.trim().match(/\S+/g) || []).length;
    const minutes = Math.max(1, Math.ceil(words / 220));
    deskMetrics.textContent = `${words.toLocaleString()} palabras · ${minutes} min de lectura`;
  }

  function markDirty() {
    if (!isDirty) {
      isDirty = true;
      if (publishBtn) {
        publishBtn.style.opacity = '1';
      }
    }
  }

  // 2. TITLE ENTER KEY -> JUMP TO BODY
  if (postTitle) {
    postTitle.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        if (window.pmEditor) {
          window.pmEditor.commands.focus('start');
        } else if (fallbackEditor) {
          fallbackEditor.focus();
        }
      }
    });
    postTitle.addEventListener('input', () => {
      markDirty();
      if (window.triggerAutosave) window.triggerAutosave();
    });
  }

  // 3. MOUNT PROSEMIRROR (TIPTAP ENGINE)
  if (window.KutProseMirror && pmMount) {
    const { Editor, Extension, Node, StarterKit, Underline, Highlight, Link, Image, Placeholder } = window.KutProseMirror;

    const TextAlign = Extension ? Extension.create({
      name: 'textAlign',
      addOptions() {
        return {
          types: ['heading', 'paragraph', 'blockquote'],
          alignments: ['left', 'center', 'right', 'justify'],
          defaultAlignment: 'left',
        };
      },
      addGlobalAttributes() {
        return [
          {
            types: this.options.types,
            attributes: {
              textAlign: {
                default: this.options.defaultAlignment,
                parseHTML: element => element.style.textAlign || this.options.defaultAlignment,
                renderHTML: attributes => {
                  if (!attributes.textAlign || attributes.textAlign === this.options.defaultAlignment) {
                    return {};
                  }
                  return { style: `text-align: ${attributes.textAlign}` };
                },
              },
            },
          },
        ];
      },
      addCommands() {
        return {
          setTextAlign: (alignment) => ({ commands }) => {
            if (!this.options.alignments.includes(alignment)) {
              return false;
            }
            let ran = false;
            for (const type of this.options.types) {
              if (commands.updateAttributes(type, { textAlign: alignment })) {
                ran = true;
              }
            }
            return ran;
          },
          unsetTextAlign: () => ({ commands }) => {
            let ran = false;
            for (const type of this.options.types) {
              if (commands.resetAttributes(type, 'textAlign')) {
                ran = true;
              }
            }
            return ran;
          },
          toggleTextAlign: (alignment) => ({ editor, commands }) => {
            if (!this.options.alignments.includes(alignment)) {
              return false;
            }
            if (editor.isActive({ textAlign: alignment })) {
              return commands.unsetTextAlign();
            }
            return commands.setTextAlign(alignment);
          },
        };
      },
      addKeyboardShortcuts() {
        return {
          'Mod-Shift-l': () => this.editor.commands.setTextAlign('left'),
          'Mod-Shift-e': () => this.editor.commands.setTextAlign('center'),
          'Mod-Shift-r': () => this.editor.commands.setTextAlign('right'),
          'Mod-Shift-j': () => this.editor.commands.setTextAlign('justify'),
        };
      },
    }) : null;

    const CustomImage = (Image && typeof Image.extend === 'function') ? Image.extend({
      addAttributes() {
        return {
          ...this.parent?.(),
          width: {
            default: null,
            parseHTML: element => element.getAttribute('width') || element.style.width || null,
            renderHTML: attributes => {
              if (!attributes.width) return {};
              return { width: attributes.width };
            }
          },
          align: {
            default: 'center',
            parseHTML: element => {
              const a = element.getAttribute('data-align');
              if (a && ['left', 'right', 'center', 'full'].includes(a)) return a;
              if (element.classList.contains('align-left') || element.style.float === 'left') return 'left';
              if (element.classList.contains('align-right') || element.style.float === 'right') return 'right';
              if (element.classList.contains('align-full')) return 'full';
              if (element.classList.contains('align-center') || element.style.margin?.includes('auto')) return 'center';
              return 'center';
            },
            renderHTML: attributes => {
              const a = attributes.align || 'center';
              return {
                'data-align': a,
                class: `prose-image align-${a}`
              };
            }
          },
          href: {
            default: null,
            parseHTML: element => {
              const parentA = element.closest('a');
              return element.getAttribute('data-href') || (parentA ? parentA.getAttribute('href') : null) || element.getAttribute('href') || null;
            },
            renderHTML: attributes => {
              if (!attributes.href) return {};
              return {
                'data-href': attributes.href
              };
            }
          }
        };
      },
      renderHTML({ node, HTMLAttributes }) {
        const align = node.attrs.align || 'center';
        const width = node.attrs.width || null;
        const href = node.attrs.href || null;
        let style = '';

        if (align === 'left') {
          style = 'float: left; margin: 0.6rem 1.6rem 1rem 0; display: block;';
          if (width) style += ` width: ${width}; max-width: 100%;`;
          else style += ' max-width: 50%;';
        } else if (align === 'right') {
          style = 'float: right; margin: 0.6rem 0 1rem 1.6rem; display: block;';
          if (width) style += ` width: ${width}; max-width: 100%;`;
          else style += ' max-width: 50%;';
        } else if (align === 'full') {
          style = 'display: block; width: 100%; max-width: 100%; margin: 1.8rem auto; float: none; clear: both;';
        } else {
          // center (default)
          style = 'display: block; margin: 1.5rem auto; float: none; clear: both;';
          if (width) style += ` width: ${width}; max-width: 100%;`;
        }

        const mergedAttrs = {
          ...this.options?.HTMLAttributes,
          ...HTMLAttributes,
          class: `prose-image align-${align}`,
          'data-align': align,
          style: style.trim()
        };
        if (width) {
          mergedAttrs.width = width;
        }

        if (href) {
          mergedAttrs['data-href'] = href;
          return [
            'a',
            {
              href: href,
              target: '_blank',
              rel: 'noopener noreferrer',
              class: `prose-image-link align-${align}`,
              style: align === 'left' ? 'float: left; display: block; clear: none;' : (align === 'right' ? 'float: right; display: block; clear: none;' : (align === 'full' ? 'display: block; width: 100%;' : 'display: block; text-align: center;'))
            },
            ['img', mergedAttrs]
          ];
        }

        return ['img', mergedAttrs];
      }
    }) : Image;

    const GalleryNode = (Node || (Image ? Image.extend : null)) ? (Node || Image).create({
      name: 'gallery',
      group: 'block',
      atom: true,
      draggable: true,
      selectable: true,
      addAttributes() {
        return {
          layout: {
            default: 'grid',
            parseHTML: element => element.getAttribute('data-layout') || 'grid'
          },
          columns: {
            default: 3,
            parseHTML: element => parseInt(element.getAttribute('data-columns')) || 3
          },
          images: {
            default: [],
            parseHTML: element => {
              const raw = element.getAttribute('data-images');
              if (raw) {
                try { return JSON.parse(raw); } catch (e) {}
                try { return JSON.parse(decodeURIComponent(raw)); } catch (e) {}
              }
              const list = [];
              element.querySelectorAll('figure.kutblog-gallery-item, figure, img').forEach(el => {
                const img = el.tagName === 'IMG' ? el : el.querySelector('img');
                const cap = el.querySelector('figcaption');
                if (img && img.src) {
                  list.push({
                    url: img.src,
                    alt: img.alt || '',
                    caption: cap ? cap.textContent.trim() : ''
                  });
                }
              });
              return list;
            }
          }
        };
      },
      parseHTML() {
        return [
          {
            tag: 'div.kutblog-gallery'
          }
        ];
      },
      renderHTML({ node }) {
        const layout = node.attrs.layout || 'grid';
        const columns = node.attrs.columns || 3;
        const images = Array.isArray(node.attrs.images) ? node.attrs.images : [];

        const isCarousel = layout === 'carousel';
        const innerContent = isCarousel
          ? [
              'div',
              { class: 'kutblog-gallery-carousel' },
              [
                'div',
                { class: 'kutblog-carousel-track' },
                ...images.map(img => [
                  'figure',
                  { class: 'kutblog-gallery-item' },
                  ['img', { src: img.url, alt: img.alt || '', loading: 'lazy' }],
                  ...(img.caption ? [['figcaption', {}, img.caption]] : [])
                ])
              ],
              ['button', { type: 'button', class: 'kutblog-carousel-btn prev', 'aria-label': 'Anterior' }, '‹'],
              ['button', { type: 'button', class: 'kutblog-carousel-btn next', 'aria-label': 'Siguiente' }, '›'],
              [
                'div',
                { class: 'kutblog-carousel-dots' },
                ...images.map((_, i) => [
                  'button',
                  { type: 'button', class: 'kutblog-carousel-dot' + (i === 0 ? ' active' : ''), 'data-slide': String(i), 'aria-label': `Slide ${i + 1}` }
                ])
              ]
            ]
          : [
              'div',
              { class: `kutblog-gallery-grid cols-${columns}`, style: `--gallery-cols: ${columns};` },
              ...images.map(img => [
                'figure',
                { class: 'kutblog-gallery-item' },
                ['img', { src: img.url, alt: img.alt || '', loading: 'lazy' }],
                ...(img.caption ? [['figcaption', {}, img.caption]] : [])
              ])
            ];

        return [
          'div',
          {
            class: `kutblog-gallery layout-${layout}`,
            'data-layout': layout,
            'data-columns': columns,
            'data-images': JSON.stringify(images)
          },
          innerContent
        ];
      },
      addNodeView() {
        return ({ node, getPos, editor }) => {
          const dom = document.createElement('div');
          dom.className = 'kutblog-gallery-editor-block';
          dom.style.position = 'relative';
          dom.style.margin = '2rem 0';
          dom.style.border = '1px dashed var(--border, rgba(255,255,255,0.18))';
          dom.style.borderRadius = '12px';
          dom.style.padding = '12px';
          dom.style.background = 'var(--surface, rgba(0,0,0,0.03))';

          function renderView(attrs) {
            const layout = attrs.layout || 'grid';
            const cols = attrs.columns || 3;
            const imgs = Array.isArray(attrs.images) ? attrs.images : [];

            dom.innerHTML = '';

            const bar = document.createElement('div');
            bar.style.display = 'flex';
            bar.style.alignItems = 'center';
            bar.style.justifyContent = 'space-between';
            bar.style.marginBottom = '12px';
            bar.style.flexWrap = 'wrap';
            bar.style.gap = '8px';

            const label = document.createElement('span');
            label.style.fontSize = '0.82rem';
            label.style.fontWeight = '600';
            label.style.color = 'var(--text-muted, #71717a)';
            label.style.display = 'inline-flex';
            label.style.alignItems = 'center';
            label.style.gap = '6px';
            const icon = layout === 'carousel' ? '↔' : '⊞';
            const layoutName = layout === 'carousel' ? 'Carrusel' : `Cuadrícula (${cols} cols)`;
            label.innerHTML = `<strong>${icon} Galería:</strong> ${layoutName} · ${imgs.length} fotos`;
            bar.appendChild(label);

            const actions = document.createElement('div');
            actions.style.display = 'inline-flex';
            actions.style.gap = '6px';

            const editBtn = document.createElement('button');
            editBtn.type = 'button';
            editBtn.className = 'btn btn-secondary btn-sm';
            editBtn.style.padding = '3px 10px';
            editBtn.style.fontSize = '0.78rem';
            editBtn.innerHTML = '✏️ Editar galería';
            editBtn.onclick = (e) => {
              e.stopPropagation();
              e.preventDefault();
              openGalleryBuilderModal({
                layout: attrs.layout || 'grid',
                columns: attrs.columns || 3,
                images: imgs
              }, (newAttrs) => {
                if (typeof getPos === 'function') {
                  editor.chain().setNodeSelection(getPos()).updateAttributes('gallery', newAttrs).focus().run();
                }
              });
            };
            actions.appendChild(editBtn);

            const delBtn = document.createElement('button');
            delBtn.type = 'button';
            delBtn.className = 'btn btn-secondary btn-sm';
            delBtn.style.padding = '3px 8px';
            delBtn.style.fontSize = '0.78rem';
            delBtn.style.color = '#ef4444';
            delBtn.title = 'Eliminar galería';
            delBtn.innerHTML = '🗑';
            delBtn.onclick = (e) => {
              e.stopPropagation();
              e.preventDefault();
              if (confirm('¿Eliminar esta galería de fotos?')) {
                if (typeof getPos === 'function') {
                  editor.chain().deleteRange({ from: getPos(), to: getPos() + 1 }).focus().run();
                }
              }
            };
            actions.appendChild(delBtn);

            bar.appendChild(actions);
            dom.appendChild(bar);

            const preview = document.createElement('div');
            if (imgs.length === 0) {
              preview.innerHTML = '<div style="text-align:center; padding:20px; color:var(--text-muted); font-size:0.85rem;">Galería vacía. Pulsa en "Editar galería" para añadir fotos.</div>';
            } else if (layout === 'carousel') {
              preview.style.display = 'flex';
              preview.style.gap = '10px';
              preview.style.overflowX = 'auto';
              preview.style.padding = '6px 0';
              imgs.forEach((im, i) => {
                const card = document.createElement('div');
                card.style.flex = '0 0 150px';
                card.style.position = 'relative';
                card.style.borderRadius = '8px';
                card.style.overflow = 'hidden';
                card.style.border = '1px solid var(--border, rgba(255,255,255,0.1))';
                card.style.background = '#000';
                card.innerHTML = `<img src="${im.url}" style="width:100%; height:105px; object-fit:cover; display:block;"><div style="font-size:0.75rem; color:#fff; background:rgba(0,0,0,0.7); padding:4px 6px; text-align:center; white-space:nowrap; overflow:hidden; text-overflow:ellipsis;">#${i+1} ${im.caption || ''}</div>`;
                preview.appendChild(card);
              });
            } else {
              preview.style.display = 'grid';
              preview.style.gap = '8px';
              preview.style.gridTemplateColumns = `repeat(${Math.min(cols, 4)}, 1fr)`;
              imgs.forEach((im) => {
                const card = document.createElement('div');
                card.style.position = 'relative';
                card.style.borderRadius = '8px';
                card.style.overflow = 'hidden';
                card.style.border = '1px solid var(--border, rgba(255,255,255,0.1))';
                card.style.background = 'rgba(0,0,0,0.05)';
                card.innerHTML = `<img src="${im.url}" style="width:100%; height:95px; object-fit:cover; display:block;">${im.caption ? `<div style="font-size:0.75rem; padding:3px 6px; text-align:center; white-space:nowrap; overflow:hidden; text-overflow:ellipsis;">${im.caption}</div>` : ''}`;
                preview.appendChild(card);
              });
            }
            dom.appendChild(preview);
          }

          renderView(node.attrs);

          return {
            dom,
            update: (updatedNode) => {
              if (updatedNode.type !== node.type) return false;
              renderView(updatedNode.attrs);
              return true;
            }
          };
        };
      },
      addCommands() {
        return {
          setGallery: attrs => ({ commands }) => {
            return commands.insertContent({
              type: this.name,
              attrs: attrs
            });
          }
        };
      }
    }) : null;

    const EmbedNode = Node ? Node.create({
      name: 'embedBlock',
      group: 'block',
      atom: true,
      selectable: true,
      draggable: true,
      addAttributes() {
        return {
          src: { default: '' },
          title: { default: 'Video embed' }
        };
      },
      parseHTML() {
        return [
          {
            tag: 'div.yt-embed',
            getAttrs: el => {
              const iframe = el.querySelector('iframe');
              if (!iframe) return false;
              return {
                src: iframe.getAttribute('src') || '',
                title: iframe.getAttribute('title') || 'Video embed'
              };
            }
          },
          {
            tag: 'iframe',
            getAttrs: el => {
              const src = el.getAttribute('src') || '';
              if (!src) return false;
              return {
                src,
                title: el.getAttribute('title') || 'Video embed'
              };
            }
          }
        ];
      },
      renderHTML({ HTMLAttributes }) {
        return [
          'div',
          { class: 'yt-embed' },
          [
            'iframe',
            {
              src: HTMLAttributes.src,
              title: HTMLAttributes.title || 'Video embed',
              allowfullscreen: 'allowfullscreen',
              loading: 'lazy'
            }
          ]
        ];
      }
    }) : null;

    const extensions = [
      StarterKit.configure({
        heading: { levels: [2, 3, 4] },
        codeBlock: { HTMLAttributes: { class: 'prose-code-block' } },
        blockquote: { HTMLAttributes: { class: 'prose-blockquote' } }
      }),
      Underline,
      Highlight.configure({ multicolor: false }),
      Link.configure({
        openOnClick: false,
        HTMLAttributes: { class: 'prose-link' }
      }),
      (CustomImage || Image).configure({
        inline: false
      }),
      Placeholder.configure({
        placeholder: 'Comienza a escribir tu historia, o pulsa "/" para insertar bloques...'
      })
    ];
    if (TextAlign) extensions.push(TextAlign);
    if (GalleryNode) extensions.push(GalleryNode);
    if (EmbedNode) extensions.push(EmbedNode);

    if (Node) {
      const TableNode = Node.create({
        name: 'table',
        group: 'block',
        content: 'tableRow+',
        tableRole: 'table',
        isolating: true,
        parseHTML() {
          return [{ tag: 'table' }];
        },
        renderHTML() {
          return ['table', { style: 'width:100%; border-collapse:collapse; margin:1.25rem 0; border:1px solid var(--border);' }, ['tbody', 0]];
        }
      });

      const TableRowNode = Node.create({
        name: 'tableRow',
        content: '(tableCell | tableHeader)+',
        tableRole: 'row',
        parseHTML() {
          return [{ tag: 'tr' }];
        },
        renderHTML() {
          return ['tr', 0];
        }
      });

      const TableHeaderNode = Node.create({
        name: 'tableHeader',
        content: 'block+',
        tableRole: 'header_cell',
        isolating: true,
        addAttributes() {
          return {
            colspan: { default: 1, parseHTML: el => parseInt(el.getAttribute('colspan') || '1', 10) || 1, renderHTML: attrs => attrs.colspan > 1 ? { colspan: attrs.colspan } : {} },
            rowspan: { default: 1, parseHTML: el => parseInt(el.getAttribute('rowspan') || '1', 10) || 1, renderHTML: attrs => attrs.rowspan > 1 ? { rowspan: attrs.rowspan } : {} }
          };
        },
        parseHTML() {
          return [{ tag: 'th' }];
        },
        renderHTML({ HTMLAttributes }) {
          return ['th', Object.assign({}, HTMLAttributes, { style: 'border:1px solid var(--border); padding:8px 12px; text-align:left; background:var(--bg3); font-weight:600;' }), 0];
        }
      });

      const TableCellNode = Node.create({
        name: 'tableCell',
        content: 'block+',
        tableRole: 'cell',
        isolating: true,
        addAttributes() {
          return {
            colspan: { default: 1, parseHTML: el => parseInt(el.getAttribute('colspan') || '1', 10) || 1, renderHTML: attrs => attrs.colspan > 1 ? { colspan: attrs.colspan } : {} },
            rowspan: { default: 1, parseHTML: el => parseInt(el.getAttribute('rowspan') || '1', 10) || 1, renderHTML: attrs => attrs.rowspan > 1 ? { rowspan: attrs.rowspan } : {} }
          };
        },
        parseHTML() {
          return [{ tag: 'td' }];
        },
        renderHTML({ HTMLAttributes }) {
          return ['td', Object.assign({}, HTMLAttributes, { style: 'border:1px solid var(--border); padding:8px 12px;' }), 0];
        }
      });

      extensions.push(TableNode, TableRowNode, TableHeaderNode, TableCellNode);
    }

    window.pmEditor = new Editor({
      element: pmMount,
      extensions: extensions,
      content: originalHtml || '<p></p>',
      editorProps: {
        handlePaste(view, event) {
          const cd = event.clipboardData;
          if (!cd) return false;
          const html = cd.getData('text/html') || '';
          if (/<table[\s>]/i.test(html)) {
            return false; // Let ProseMirror parse the HTML <table> natively using TableNode
          }
          const plain = (cd.getData('text/plain') || '').trim();
          const lines = plain.split(/\r?\n/).map(l => l.trim()).filter(Boolean);
          if (lines.length >= 2 && /^\|.*\|$/.test(lines[0]) && /^\|[\s:|-]+\|$/.test(lines[1])) {
            const parseRow = (line) => line.replace(/^\|/, '').replace(/\|$/, '').split('|').map(c => c.trim());
            const headers = parseRow(lines[0]);
            const rows = lines.slice(2).filter(l => /^\|.*\|$/.test(l)).map(parseRow);
            const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
            let tbl = '<table><thead><tr>' + headers.map(h => `<th>${esc(h)}</th>`).join('') + '</tr></thead><tbody>';
            rows.forEach(r => {
              tbl += '<tr>' + headers.map((_, i) => `<td>${esc(r[i] ?? '')}</td>`).join('') + '</tr>';
            });
            tbl += '</tbody></table><p></p>';
            if (window.pmEditor) {
              window.pmEditor.chain().focus().insertContent(tbl).run();
              return true;
            }
          }
          return false;
        }
      },
      onUpdate({ editor }) {
        const html = editor.getHTML();
        if (contentInput) contentInput.value = html;
        if (rawEditor) rawEditor.value = html;
        if (fallbackEditor) fallbackEditor.innerHTML = html;
        updateMetrics(editor.getText());
        markDirty();
        if (window.triggerAutosave) {
          window.triggerAutosave();
        }
        if (!editor.isActive('image')) {
          hideImageBubble();
        }
        if (typeof checkSlashTrigger === 'function') {
          checkSlashTrigger(editor);
        }
      },
      onSelectionUpdate({ editor }) {
        updateBubblePosition(editor);
      },
      onTransaction({ editor }) {
        if (!editor.isActive('image')) {
          hideImageBubble();
        }
        if (typeof checkSlashTrigger === 'function') {
          checkSlashTrigger(editor);
        }
      },
      onBlur({ editor }) {
        setTimeout(() => {
          if (!editor.isFocused) {
            const activeEl = document.activeElement;
            if (!imageBubbleMenu?.contains(activeEl) && !imageBubbleMenu?.matches(':hover')) {
              hideImageBubble();
            }
            if (!bubbleMenu?.contains(activeEl) && !bubbleMenu?.matches(':hover')) {
              if (bubbleMenu) bubbleMenu.style.display = 'none';
            }
          }
        }, 150);
      }
    });

    // Initial word count
    updateMetrics(window.pmEditor.getText());

    // Drag & Drop image upload onto ProseMirror
    pmMount.addEventListener('dragover', (e) => e.preventDefault());
    pmMount.addEventListener('drop', (e) => {
      const files = Array.from(e.dataTransfer?.files || []).filter(f => f.type.startsWith('image/'));
      if (files.length > 0) {
        e.preventDefault();
        files.forEach(uploadAndInsertPmImage);
      }
    });

    // Ensure clicking an image in ProseMirror selects the image node and triggers the toolbar
    pmMount.addEventListener('click', (e) => {
      const img = e.target.closest('img');
      if (img && window.pmEditor) {
        e.preventDefault();
        try {
          const pos = window.pmEditor.view.posAtDOM(img, 0);
          if (typeof pos === 'number') {
            window.pmEditor.chain().focus().setNodeSelection(pos).run();
            updateBubblePosition(window.pmEditor);
          }
        } catch (err) {}
      }
    });

    pmMount.addEventListener('mouseup', () => {
      setTimeout(() => {
        if (window.pmEditor) updateBubblePosition(window.pmEditor);
      }, 20);
    });

    pmMount.addEventListener('keyup', () => {
      setTimeout(() => {
        if (window.pmEditor) updateBubblePosition(window.pmEditor);
      }, 20);
    });

    pmMount.addEventListener('input', () => {
      setTimeout(() => {
        if (window.pmEditor && typeof checkSlashTrigger === 'function') {
          checkSlashTrigger(window.pmEditor);
        }
      }, 10);
    });

  } else if (fallbackEditor) {
    // Fallback if bundle fails to load
    fallbackEditor.innerHTML = originalHtml || '';
    fallbackEditor.style.display = 'block';
    updateMetrics(fallbackEditor.innerText || '');
    fallbackEditor.addEventListener('input', () => {
      const html = fallbackEditor.innerHTML;
      if (contentInput) contentInput.value = html;
      if (rawEditor) rawEditor.value = html;
      updateMetrics(fallbackEditor.innerText || '');
      markDirty();
    });
  }

  async function uploadAndInsertPmImage(file) {
    const fd = new FormData();
    fd.append('upload', file);
    fd.append('csrf', KUTBLOG_EDITOR.csrf);
    try {
      const r = await fetch('/admin/media.php', { method: 'POST', body: fd });
      const txt = await r.text();
      // Match uploaded filename or path
      const m = txt.match(/media\/([^\s"'<>]+\.(?:jpg|jpeg|png|webp|gif|avif))/i);
      if (m && window.pmEditor) {
        const fullUrl = KUTBLOG_EDITOR.baseUrl + '/' + m[0];
        window.pmEditor.chain().focus().setImage({ src: fullUrl, alt: file.name }).run();
      }
    } catch(err) {
      console.warn('Upload image error:', err);
    }
  }

  // 4. FLOATING BUBBLE SELECTION MENU & IMAGE ALIGNMENT MENU
  function updateBubblePosition(editor) {
    if (!editor || !editor.view) return;
    const isWysiwyg = (window.currentEditorMode === 'wysiwyg' || mode === 'wysiwyg' || mode === 'visual');
    if (!isWysiwyg) {
      hideImageBubble();
      if (bubbleMenu) bubbleMenu.style.display = 'none';
      return;
    }
    const { from, to, empty } = editor.state.selection;

    // Check if an image node is selected
    if (editor.isActive('image')) {
      if (bubbleMenu) bubbleMenu.style.display = 'none';
      if (imageBubbleMenu) {
        const attrs = editor.getAttributes('image');
        const align = attrs.align || 'center';
        const width = attrs.width || '100%';
        const href = attrs.href || '';

        imageBubbleMenu.querySelectorAll('[data-img-align]').forEach(btn => {
          btn.classList.toggle('active', btn.getAttribute('data-img-align') === align);
        });

        imageBubbleMenu.querySelectorAll('[data-size]').forEach(btn => {
          btn.classList.toggle('active', btn.getAttribute('data-size') === width || (width === '100%' && btn.getAttribute('data-size') === '100%'));
        });

        const linkBtn = imageBubbleMenu.querySelector('#img-btn-link');
        if (linkBtn) {
          linkBtn.classList.toggle('active', Boolean(href));
          linkBtn.title = href ? `Enlace: ${href} (clic para editar o quitar)` : 'Insertar o editar enlace (abrir en pestaña nueva)';
        }

        const view = editor.view;
        let nodeDom = null;
        if (typeof view.nodeDOM === 'function') {
          const dom = view.nodeDOM(from);
          if (dom) {
            nodeDom = (dom.tagName === 'IMG') ? dom : dom.querySelector('img');
          }
        }
        if (!nodeDom) {
          const selected = view.dom.querySelector('.ProseMirror-selectednode');
          if (selected) {
            nodeDom = (selected.tagName === 'IMG') ? selected : selected.querySelector('img');
          }
        }
        const imgRect = (nodeDom && typeof nodeDom.getBoundingClientRect === 'function') ? nodeDom.getBoundingClientRect() : null;

        showImageBubble();
        const menuRect = imageBubbleMenu.getBoundingClientRect();

        let left, top;
        if (imgRect && imgRect.width > 0) {
          left = imgRect.left + (imgRect.width / 2) - (menuRect.width / 2);
          top = imgRect.top - menuRect.height - 8;
          if (top < 10) {
            top = imgRect.bottom + 8;
          }
        } else {
          const start = view.coordsAtPos(from);
          const end = view.coordsAtPos(to);
          left = ((start.left + end.left) / 2) - (menuRect.width / 2);
          top = start.top - menuRect.height - 8;
          if (top < 10) {
            top = end.bottom + 8;
          }
        }

        imageBubbleMenu.style.position = 'fixed';
        imageBubbleMenu.style.left = `${Math.max(10, Math.min(window.innerWidth - menuRect.width - 10, left))}px`;
        imageBubbleMenu.style.top = `${Math.max(10, top)}px`;
        imageBubbleMenu.style.zIndex = '9999';
      }
      return;
    } else {
      hideImageBubble();
    }

    if (!bubbleMenu) return;
    if (empty) {
      bubbleMenu.style.display = 'none';
      return;
    }

    // Toggle active classes on bubble buttons
    bubbleMenu.querySelector('[data-cmd="bold"]')?.classList.toggle('active', editor.isActive('bold'));
    bubbleMenu.querySelector('[data-cmd="italic"]')?.classList.toggle('active', editor.isActive('italic'));
    bubbleMenu.querySelector('[data-cmd="underline"]')?.classList.toggle('active', editor.isActive('underline'));
    bubbleMenu.querySelector('[data-cmd="strikeThrough"]')?.classList.toggle('active', editor.isActive('strike'));
    bubbleMenu.querySelector('[data-cmd="highlight"]')?.classList.toggle('active', editor.isActive('highlight'));
    bubbleMenu.querySelector('[data-cmd="code"]')?.classList.toggle('active', editor.isActive('code'));
    bubbleMenu.querySelector('[data-cmd="align-left"]')?.classList.toggle('active', editor.isActive({ textAlign: 'left' }));
    bubbleMenu.querySelector('[data-cmd="align-center"]')?.classList.toggle('active', editor.isActive({ textAlign: 'center' }));
    bubbleMenu.querySelector('[data-cmd="align-right"]')?.classList.toggle('active', editor.isActive({ textAlign: 'right' }));
    bubbleMenu.querySelector('[data-cmd="link"]')?.classList.toggle('active', editor.isActive('link'));

    const view = editor.view;
    const start = view.coordsAtPos(from);
    const end = view.coordsAtPos(to);

    bubbleMenu.style.display = 'flex';
    const menuRect = bubbleMenu.getBoundingClientRect();
    const left = ((start.left + end.left) / 2) - (menuRect.width / 2);
    let top = start.top - menuRect.height - 10;
    if (top < 10) {
      top = end.bottom + 10;
    }

    bubbleMenu.style.position = 'fixed';
    bubbleMenu.style.left = `${Math.max(10, Math.min(window.innerWidth - menuRect.width - 10, left))}px`;
    bubbleMenu.style.top = `${Math.max(10, top)}px`;
    bubbleMenu.style.zIndex = '9999';
  }

  // Handle image alignment toolbar buttons
  imageBubbleMenu?.querySelectorAll('[data-img-align]').forEach(btn => {
    btn.addEventListener('mousedown', (e) => {
      e.preventDefault();
      const align = btn.getAttribute('data-img-align');
      if (window.pmEditor) {
        window.pmEditor.chain().focus().updateAttributes('image', { align }).run();
        updateBubblePosition(window.pmEditor);
        setTimeout(() => { if (window.pmEditor) updateBubblePosition(window.pmEditor); }, 30);
      }
    });
  });

  // Handle image size presets
  imageBubbleMenu?.querySelectorAll('[data-size]').forEach(btn => {
    btn.addEventListener('mousedown', (e) => {
      e.preventDefault();
      const width = btn.getAttribute('data-size');
      if (window.pmEditor) {
        window.pmEditor.chain().focus().updateAttributes('image', { width }).run();
        updateBubblePosition(window.pmEditor);
        setTimeout(() => { if (window.pmEditor) updateBubblePosition(window.pmEditor); }, 30);
      }
    });
  });

  // Handle custom size prompt
  imageBubbleMenu?.querySelector('#img-btn-custom-size')?.addEventListener('mousedown', (e) => {
    e.preventDefault();
    if (window.pmEditor) {
      const currentWidth = window.pmEditor.getAttributes('image').width || '100%';
      const newWidth = prompt('Introduce el ancho deseado para la imagen (ej: 400px, 60%, 350px):', currentWidth);
      if (newWidth !== null && newWidth.trim()) {
        const val = newWidth.trim();
        const formatted = /^\d+$/.test(val) ? val + 'px' : val;
        window.pmEditor.chain().focus().updateAttributes('image', { width: formatted }).run();
        updateBubblePosition(window.pmEditor);
      }
    }
  });

  imageBubbleMenu?.querySelector('#img-btn-alt')?.addEventListener('mousedown', (e) => {
    e.preventDefault();
    if (window.pmEditor) {
      const currentAlt = window.pmEditor.getAttributes('image').alt || '';
      const newAlt = prompt('Texto alternativo (alt) de la imagen:', currentAlt);
      if (newAlt !== null) {
        window.pmEditor.chain().focus().updateAttributes('image', { alt: newAlt }).run();
      }
    }
  });

  imageBubbleMenu?.querySelector('#img-btn-link')?.addEventListener('mousedown', (e) => {
    e.preventDefault();
    if (window.pmEditor) {
      const currentHref = window.pmEditor.getAttributes('image').href || '';
      const newHref = prompt('Introduce la URL del enlace para la imagen (se abrirá en pestaña nueva, o déjalo vacío para eliminarlo):', currentHref);
      if (newHref !== null) {
        const clean = newHref.trim();
        if (clean === '') {
          window.pmEditor.chain().focus().updateAttributes('image', { href: null }).run();
        } else {
          let finalHref = clean;
          if (!/^https?:\/\//i.test(finalHref) && !finalHref.startsWith('/') && !finalHref.startsWith('#')) {
            finalHref = 'https://' + finalHref;
          }
          window.pmEditor.chain().focus().updateAttributes('image', { href: finalHref }).run();
        }
        updateBubblePosition(window.pmEditor);
        setTimeout(() => { if (window.pmEditor) updateBubblePosition(window.pmEditor); }, 30);
      }
    }
  });

  function findImagePos(img, view) {
    if (!img || !view) return null;
    try {
      const rawPos = view.posAtDOM(img, 0);
      if (typeof rawPos === 'number') {
        if (view.state.doc.nodeAt(rawPos)?.type?.name === 'image') return rawPos;
        if (rawPos > 0 && view.state.doc.nodeAt(rawPos - 1)?.type?.name === 'image') return rawPos - 1;
      }
    } catch(e) {}
    try {
      const src = img.getAttribute('src');
      let found = null;
      view.state.doc.descendants((node, pos) => {
        if (found !== null) return false;
        if (node.type.name === 'image' && node.attrs.src === src) {
          found = pos;
          return false;
        }
      });
      return found;
    } catch(e) {}
    return null;
  }

  // Handle delete image button
  imageBubbleMenu?.querySelector('#img-btn-delete')?.addEventListener('mousedown', (e) => {
    e.preventDefault();
    e.stopPropagation();
    hideImageBubble();
    if (window.pmEditor) {
      window.pmEditor.chain().focus().deleteSelection().run();
      hideImageBubble();
      setTimeout(hideImageBubble, 30);
      setTimeout(hideImageBubble, 100);
    }
  });

  // Clicking an image in the editor directly selects it
  pmMount?.addEventListener('click', (e) => {
    const img = e.target.closest('img');
    if (img && window.pmEditor) {
      e.preventDefault();
      const pos = findImagePos(img, window.pmEditor.view);
      if (typeof pos === 'number' && pos >= 0) {
        window.pmEditor.chain().focus().setNodeSelection(pos).run();
        updateBubblePosition(window.pmEditor);
      }
    }
  });

  // Backspace or Delete key removes selected image
  pmMount?.addEventListener('keydown', (e) => {
    if ((e.key === 'Backspace' || e.key === 'Delete') && window.pmEditor && window.pmEditor.isActive('image')) {
      e.preventDefault();
      hideImageBubble();
      window.pmEditor.chain().focus().deleteSelection().run();
      hideImageBubble();
      setTimeout(hideImageBubble, 50);
    }
  });

  bubbleMenu?.querySelectorAll('.bubble-btn').forEach(btn => {
    btn.addEventListener('mousedown', (e) => {
      e.preventDefault();
      const cmd = btn.getAttribute('data-cmd');
      if (window.pmEditor) {
        if (cmd === 'bold') window.pmEditor.chain().focus().toggleBold().run();
        else if (cmd === 'italic') window.pmEditor.chain().focus().toggleItalic().run();
        else if (cmd === 'underline') window.pmEditor.chain().focus().toggleUnderline().run();
        else if (cmd === 'strikeThrough') window.pmEditor.chain().focus().toggleStrike().run();
        else if (cmd === 'highlight') window.pmEditor.chain().focus().toggleHighlight().run();
        else if (cmd === 'code') window.pmEditor.chain().focus().toggleCode().run();
        else if (cmd === 'align-left') window.pmEditor.chain().focus().setTextAlign('left').run();
        else if (cmd === 'align-center') window.pmEditor.chain().focus().setTextAlign('center').run();
        else if (cmd === 'align-right') window.pmEditor.chain().focus().setTextAlign('right').run();
        else if (cmd === 'link') {
          const prev = window.pmEditor.getAttributes('link').href || '';
          const url = prompt('Introduce la URL del enlace:', prev);
          if (url === null) return;
          if (url === '') window.pmEditor.chain().focus().unsetLink().run();
          else window.pmEditor.chain().focus().setLink({ href: url }).run();
        } else if (cmd === 'gallery') {
          openGalleryBuilderModal();
        }
        updateBubblePosition(window.pmEditor);
      } else {
        if (cmd === 'align-left') document.execCommand('justifyLeft', false, null);
        else if (cmd === 'align-center') document.execCommand('justifyCenter', false, null);
        else if (cmd === 'align-right') document.execCommand('justifyRight', false, null);
        else document.execCommand(cmd, false, null);
      }
    });
  });

  // 5. SLASH COMMAND PALETTE (/)
  let slashActive = false;
  let slashIdx = 0;
  let slashTouchStartX = 0;
  let slashTouchStartY = 0;
  let slashIsScrolling = false;
  let lastSlashExecTime = 0;

  function getVisibleSlashItems() {
    if (!slashMenu) return [];
    return Array.from(slashMenu.querySelectorAll('.slash-item')).filter(it => it.style.display !== 'none');
  }

  function filterSlashItems(query = '') {
    if (!slashMenu) return 0;
    const allItems = slashMenu.querySelectorAll('.slash-item');
    let count = 0;
    allItems.forEach(it => {
      const cmd = (it.getAttribute('data-cmd') || '').toLowerCase();
      const title = (it.querySelector('.slash-title')?.textContent || '').toLowerCase();
      const desc = (it.querySelector('.slash-desc')?.textContent || '').toLowerCase();
      const match = !query || cmd.includes(query) || title.includes(query) || desc.includes(query);
      it.style.display = match ? 'flex' : 'none';
      if (match) count++;
    });
    const visible = getVisibleSlashItems();
    if (slashIdx >= visible.length) slashIdx = 0;
    updateSlashSelection(false);
    return count;
  }

  function closeSlashMenu() {
    slashActive = false;
    slashIsScrolling = false;
    if (slashMenu) slashMenu.style.display = 'none';
  }

  function checkSlashTrigger(editor) {
    if (!editor || !slashMenu) return;
    const isWysiwyg = (window.currentEditorMode === 'wysiwyg' || mode === 'wysiwyg' || mode === 'visual');
    if (!isWysiwyg) {
      if (slashActive) closeSlashMenu();
      return;
    }

    const { $from, empty } = editor.state.selection;
    if (!empty) {
      if (slashActive) closeSlashMenu();
      return;
    }

    // Clean invisible characters like zero-width spaces (\u200B, \uFEFF) and NBSP (\u00A0)
    // which iOS Safari / WebKit automatically inserts into empty contenteditable blocks
    const rawText = $from.parent.textContent || '';
    const cleanText = rawText.replace(/[\u200B\uFEFF\u00A0]/g, '').trimStart();

    if (cleanText.startsWith('/')) {
      const query = cleanText.slice(1).toLowerCase().trim();
      openSlashMenu(query);
    } else if (slashActive) {
      closeSlashMenu();
    }
  }
  window.checkSlashTrigger = checkSlashTrigger;

  function openSlashMenu(query = '') {
    if (!slashMenu || !window.pmEditor) return;

    const count = filterSlashItems(query);
    if (count === 0) {
      closeSlashMenu();
      return;
    }

    const { from } = window.pmEditor.state.selection;
    let coords = null;
    try {
      coords = window.pmEditor.view.coordsAtPos(from);
    } catch (err) {}

    slashMenu.style.position = 'fixed';
    slashMenu.style.zIndex = '9999';
    slashMenu.style.display = 'block';
    slashActive = true;
    slashIsScrolling = false;
    slashMenu.scrollTop = 0;
    updateSlashSelection(false);

    // Use visualViewport for iOS Safari / virtual keyboard awareness
    const vv = window.visualViewport;
    const vpWidth = vv ? vv.width : window.innerWidth;
    const vpHeight = vv ? vv.height : window.innerHeight;
    const vpTop = vv ? vv.offsetTop : 0;
    const vpLeft = vv ? vv.offsetLeft : 0;

    const maxAllowedHeight = Math.max(160, Math.min(340, Math.floor(vpHeight - 40)));
    slashMenu.style.maxHeight = `${maxAllowedHeight}px`;

    const menuRect = slashMenu.getBoundingClientRect();
    const menuWidth = Math.min(menuRect.width || 290, vpWidth - 20);
    const menuHeight = Math.min(menuRect.height || 260, maxAllowedHeight);

    let top = 80;
    let left = 10;

    if (coords && coords.bottom > 0) {
      left = Math.max(10, Math.min(vpWidth - menuWidth - 10, coords.left));

      // Check if menu fits below the cursor above the virtual keyboard
      if (coords.bottom + menuHeight + 10 <= vpTop + vpHeight) {
        top = coords.bottom + 6;
      } else if (coords.top - menuHeight - 10 >= vpTop) {
        // Position above the cursor
        top = coords.top - menuHeight - 6;
      } else {
        // Center within available visible viewport
        top = Math.max(10, vpTop + Math.max(0, Math.floor((vpHeight - menuHeight) / 2)));
      }
    } else {
      left = Math.max(10, Math.floor((vpWidth - menuWidth) / 2));
      top = Math.max(10, Math.floor((vpHeight - menuHeight) / 2));
    }

    slashMenu.style.left = `${Math.round(left)}px`;
    slashMenu.style.top = `${Math.round(top)}px`;
  }

  function updateSlashSelection(scroll = false) {
    if (!slashMenu) return;
    const items = getVisibleSlashItems();
    items.forEach((it, i) => {
      it.classList.toggle('active', i === slashIdx);
      if (scroll && i === slashIdx) {
        it.scrollIntoView({ block: 'nearest' });
      }
    });
  }

  function executeSlashCommand(cmd) {
    closeSlashMenu();
    if (!window.pmEditor) return;

    const editor = window.pmEditor;
    const { $from } = editor.state.selection;
    const from = $from.start();
    const to = $from.end();
    if (to > from) {
      editor.chain().focus().deleteRange({ from, to }).run();
    }

    switch (cmd) {
      case 'h2':
        editor.chain().focus().toggleHeading({ level: 2 }).run();
        break;
      case 'h3':
        editor.chain().focus().toggleHeading({ level: 3 }).run();
        break;
      case 'quote':
        editor.chain().focus().toggleBlockquote().run();
        break;
      case 'callout':
        editor.chain().focus().insertContent('<blockquote class="callout-note"><strong>💡 Nota:</strong> Escribe tu apunte destacado aquí...</blockquote><p></p>').run();
        break;
      case 'code':
        editor.chain().focus().toggleCodeBlock().run();
        break;
      case 'ul':
        editor.chain().focus().toggleBulletList().run();
        break;
      case 'ol':
        editor.chain().focus().toggleOrderedList().run();
        break;
      case 'table':
        editor.chain().focus().insertContent('<table style="width:100%; border-collapse:collapse; margin:1.25rem 0; border:1px solid var(--border);"><thead><tr style="background:var(--bg3);"><th style="border:1px solid var(--border); padding:8px 12px; text-align:left;">Encabezado 1</th><th style="border:1px solid var(--border); padding:8px 12px; text-align:left;">Encabezado 2</th></tr></thead><tbody><tr><td style="border:1px solid var(--border); padding:8px 12px;">Dato 1</td><td style="border:1px solid var(--border); padding:8px 12px;">Dato 2</td></tr><tr><td style="border:1px solid var(--border); padding:8px 12px;">Dato 3</td><td style="border:1px solid var(--border); padding:8px 12px;">Dato 4</td></tr></tbody></table><p></p>').run();
        break;
      case 'image':
        insertImage();
        break;
      case 'gallery':
        openGalleryBuilderModal();
        break;
      case 'audio':
        const audioUrl = prompt('Introduce la URL del audio (MP3, OGG, WAV o podcast):');
        if (audioUrl) {
          editor.chain().focus().insertContent(`<div class="media-audio"><audio controls src="${audioUrl}" style="width:100%;"></audio></div><p></p>`).run();
        }
        break;
      case 'video':
        const videoUrl = prompt('Introduce la URL del video (YouTube, Vimeo o archivo MP4/WebM):');
        if (videoUrl) {
          const ytMatch = videoUrl.match(/(?:youtube\.com\/(?:watch\?v=|embed\/|shorts\/)|youtu\.be\/)([a-zA-Z0-9_-]{11})/i);
          const vmMatch = videoUrl.match(/vimeo\.com\/(?:channels\/(?:\w+\/)?|groups\/(?:[^\/]*)\/videos\/|album\/(?:\d+)\/video\/|video\/|)(\d+)/i);
          if (ytMatch && ytMatch[1]) {
            editor.chain().focus().insertContent(`<div class="yt-embed"><iframe src="https://www.youtube-nocookie.com/embed/${ytMatch[1]}" allowfullscreen loading="lazy"></iframe></div><p></p>`).run();
          } else if (vmMatch && vmMatch[1]) {
            editor.chain().focus().insertContent(`<div class="yt-embed"><iframe src="https://player.vimeo.com/video/${vmMatch[1]}" allowfullscreen loading="lazy"></iframe></div><p></p>`).run();
          } else {
            editor.chain().focus().insertContent(`<div class="media-video"><video controls src="${videoUrl}" style="max-width:100%; border-radius:8px;"></video></div><p></p>`).run();
          }
        }
        break;
      case 'hr':
        editor.chain().focus().setHorizontalRule().run();
        break;
      case 'align-left':
        editor.chain().focus().setTextAlign('left').run();
        break;
      case 'align-center':
        editor.chain().focus().setTextAlign('center').run();
        break;
      case 'align-right':
        editor.chain().focus().setTextAlign('right').run();
        break;
    }
  }

  // Prevent blurring ProseMirror when interacting with slashMenu via mouse
  slashMenu?.addEventListener('mousedown', (e) => {
    e.preventDefault();
  });

  // Passive touch tracking on slashMenu to reliably distinguish tap from scroll
  slashMenu?.addEventListener('touchstart', (e) => {
    if (e.touches && e.touches.length > 0) {
      slashTouchStartX = e.touches[0].clientX;
      slashTouchStartY = e.touches[0].clientY;
      slashIsScrolling = false;
    }
  }, { passive: true });

  slashMenu?.addEventListener('touchmove', (e) => {
    if (e.touches && e.touches.length > 0) {
      const dx = Math.abs(e.touches[0].clientX - slashTouchStartX);
      const dy = Math.abs(e.touches[0].clientY - slashTouchStartY);
      if (dx > 8 || dy > 8) {
        slashIsScrolling = true;
      }
    }
  }, { passive: true });

  slashMenu?.addEventListener('touchend', () => {
    setTimeout(() => {
      slashIsScrolling = false;
    }, 150);
  }, { passive: true });

  function triggerSlashItem(item, e) {
    if (slashIsScrolling) return;
    const now = Date.now();
    if (now - lastSlashExecTime < 300) return;
    lastSlashExecTime = now;

    if (e) {
      e.preventDefault();
      e.stopPropagation();
    }
    const cmd = item.getAttribute('data-cmd');
    if (cmd) {
      executeSlashCommand(cmd);
    }
  }

  slashMenu?.querySelectorAll('.slash-item').forEach((item) => {
    item.addEventListener('click', (e) => {
      triggerSlashItem(item, e);
    });

    item.addEventListener('touchend', (e) => {
      if (slashIsScrolling) return;
      triggerSlashItem(item, e);
    });

    item.addEventListener('mouseenter', () => {
      if (!slashIsScrolling) {
        const visible = getVisibleSlashItems();
        const vIdx = visible.indexOf(item);
        if (vIdx !== -1) {
          slashIdx = vIdx;
          updateSlashSelection(false);
        }
      }
    });
  });

  window.addEventListener('keydown', (e) => {
    if (slashActive) {
      const items = getVisibleSlashItems();
      if (items.length > 0) {
        if (e.key === 'ArrowDown') {
          e.preventDefault();
          e.stopPropagation();
          slashIdx = (slashIdx + 1) % items.length;
          updateSlashSelection(true);
          return;
        }
        if (e.key === 'ArrowUp') {
          e.preventDefault();
          e.stopPropagation();
          slashIdx = (slashIdx - 1 + items.length) % items.length;
          updateSlashSelection(true);
          return;
        }
        if (e.key === 'Enter' || e.key === 'Tab') {
          e.preventDefault();
          e.stopPropagation();
          if (items[slashIdx]) {
            executeSlashCommand(items[slashIdx].getAttribute('data-cmd'));
          }
          return;
        }
        if (e.key === 'Escape') {
          e.preventDefault();
          e.stopPropagation();
          closeSlashMenu();
          return;
        }
      }
    }

    if ((e.key === '/' || e.code === 'Slash') && window.pmEditor) {
      setTimeout(() => {
        checkSlashTrigger(window.pmEditor);
      }, 20);
    }
  }, { capture: true });

  const handleOutsidePointer = (e) => {
    if (slashActive && !slashMenu.contains(e.target)) {
      closeSlashMenu();
    }
    if (imageBubbleMenu && imageBubbleMenu.style.display !== 'none') {
      if (!imageBubbleMenu.contains(e.target) && !e.target.closest('img')) {
        hideImageBubble();
      }
    }
    if (bubbleMenu && bubbleMenu.style.display !== 'none') {
      if (!bubbleMenu.contains(e.target) && !pmMount?.contains(e.target)) {
        bubbleMenu.style.display = 'none';
      }
    }
  };
  document.addEventListener('mousedown', handleOutsidePointer);
  document.addEventListener('pointerdown', handleOutsidePointer);

  window.addEventListener('scroll', () => {
    if (imageBubbleMenu && imageBubbleMenu.style.display !== 'none') {
      if (window.pmEditor && window.pmEditor.isActive('image')) {
        updateBubblePosition(window.pmEditor);
      } else {
        hideImageBubble();
      }
    }
    if (bubbleMenu && bubbleMenu.style.display !== 'none') {
      if (window.pmEditor) {
        updateBubblePosition(window.pmEditor);
      }
    }
  }, { passive: true });

  // 6. EDITOR MODE SWITCHER: WYSIWYG, RAW, MARKDOWN
  function htmlToMarkdown(html) {
    if (!html) return '';
    const div = document.createElement('div');
    div.innerHTML = html;

    function walk(node) {
      if (node.nodeType === Node.TEXT_NODE) {
        return node.textContent;
      }
      if (node.nodeType !== Node.ELEMENT_NODE) {
        return '';
      }

      const tag = node.tagName.toLowerCase();
      if (tag === 'div' && node.classList && node.classList.contains('kutblog-gallery')) {
        return `\n\n${node.outerHTML.replace(/\r?\n\s*/g, '')}\n\n`;
      }
      const inner = Array.from(node.childNodes).map(walk).join('');

      switch (tag) {
        case 'h1': return `\n\n# ${inner.trim()}\n\n`;
        case 'h2': return `\n\n## ${inner.trim()}\n\n`;
        case 'h3': return `\n\n### ${inner.trim()}\n\n`;
        case 'h4': return `\n\n#### ${inner.trim()}\n\n`;
        case 'h5': return `\n\n##### ${inner.trim()}\n\n`;
        case 'h6': return `\n\n###### ${inner.trim()}\n\n`;
        case 'p': return `\n\n${inner.trim()}\n\n`;
        case 'br': return "\n";
        case 'hr': return "\n\n---\n\n";
        case 'strong':
        case 'b': return `**${inner.trim()}**`;
        case 'em':
        case 'i': return `*${inner.trim()}*`;
        case 'del':
        case 's':
        case 'strike': return `~~${inner.trim()}~~`;
        case 'code':
          if (node.parentNode && node.parentNode.tagName.toLowerCase() === 'pre') {
            return inner;
          }
          return `\`${inner}\``;
        case 'pre': {
          const code = node.querySelector('code');
          const lang = code ? (code.className.match(/language-(\w+)/)?.[1] || '') : '';
          const txt = code ? code.textContent : node.textContent;
          return `\n\n\`\`\`${lang}\n${txt.trim()}\n\`\`\`\n\n`;
        }
        case 'blockquote': {
          const lines = inner.trim().split('\n');
          return '\n\n' + lines.map(l => `> ${l}`).join('\n') + '\n\n';
        }
        case 'ul': {
          const items = Array.from(node.children)
            .filter(c => c.tagName.toLowerCase() === 'li')
            .map(li => `- ${walk(li).trim()}`)
            .join('\n');
          return `\n\n${items}\n\n`;
        }
        case 'ol': {
          let idx = 1;
          const items = Array.from(node.children)
            .filter(c => c.tagName.toLowerCase() === 'li')
            .map(li => `${idx++}. ${walk(li).trim()}`)
            .join('\n');
          return `\n\n${items}\n\n`;
        }
        case 'li': return inner.trim();
        case 'a': {
          const href = node.getAttribute('href') || '';
          const title = node.getAttribute('title');
          const titlePart = title ? ` "${title}"` : '';
          return `[${inner.trim() || href}](${href}${titlePart})`;
        }
        case 'img': {
          const src = node.getAttribute('src') || '';
          const alt = node.getAttribute('alt') || '';
          const title = node.getAttribute('title');
          const titlePart = title ? ` "${title}"` : '';
          return `![${alt}](${src}${titlePart})`;
        }
        case 'table': {
          const rows = Array.from(node.querySelectorAll('tr'));
          if (!rows.length) return '';
          let md = '\n\n';
          rows.forEach((tr, rIdx) => {
            const cells = Array.from(tr.querySelectorAll('th, td'));
            md += '| ' + cells.map(c => walk(c).trim().replace(/\|/g, '\\|')).join(' | ') + ' |\n';
            if (rIdx === 0) {
              md += '| ' + cells.map(() => '---').join(' | ') + ' |\n';
            }
          });
          return md + '\n';
        }
        default:
          if (['iframe', 'audio', 'video', 'figure', 'details', 'summary'].includes(tag)) {
            return `\n\n${node.outerHTML}\n\n`;
          }
          return inner;
      }
    }

    let res = walk(div);
    res = res.replace(/\n{3,}/g, '\n\n').trim();
    return res;
  }

  function protectBalancedHtmlBlocks(md) {
    const blocks = [];
    let out = '';
    let i = 0;
    while (i < md.length) {
      if ((i === 0 || md[i - 1] === '\n') && md.slice(i).match(/^<div\b[^>]*class="[^"]*\bkutblog-gallery\b[^"]*"[^>]*>/i)) {
        const tagRe = /<\/?div\b[^>]*>/gi;
        tagRe.lastIndex = i;
        let depth = 0;
        let match;
        let end = -1;
        while ((match = tagRe.exec(md)) !== null) {
          if (match[0].startsWith('</')) {
            depth--;
            if (depth === 0) {
              end = tagRe.lastIndex;
              break;
            }
          } else if (!match[0].endsWith('/>')) {
            depth++;
          }
        }
        if (end !== -1) {
          const key = `\x02KBGAL${blocks.length}\x03`;
          blocks.push(md.slice(i, end));
          out += key;
          i = end;
          continue;
        }
      }
      out += md[i];
      i++;
    }
    return { md: out, blocks };
  }

  function clientSimpleMarkdown(md) {
    if (!md) return '<p></p>';
    const protectedRes = protectBalancedHtmlBlocks(md.replace(/\r\n/g, '\n'));
    const lines = protectedRes.md.split('\n');
    const out = [];
    let listType = '';
    const flushList = () => {
      if (listType) {
        out.push('</' + listType + '>');
        listType = '';
      }
    };
    const inline = (s) => s
      .replace(/\*\*\*(.*?)\*\*\*/g, '<strong><em>$1</em></strong>')
      .replace(/\*\*(.*?)\*\*/g, '<strong>$1</strong>')
      .replace(/\*(.*?)\*/g, '<em>$1</em>')
      .replace(/~~(.*?)~~/g, '<del>$1</del>')
      .replace(/`([^`]+)`/g, '<code>$1</code>')
      .replace(/!\[(.*?)\]\((.*?)\)/g, '<img alt="$1" src="$2">')
      .replace(/\[(.*?)\]\((.*?)\)/g, '<a href="$2">$1</a>');

    for (const rawLine of lines) {
      const line = rawLine;
      const ulMatch = line.match(/^\s*[-*+]\s+(.*)$/);
      const olMatch = line.match(/^\s*\d+\.\s+(.*)$/);
      const hMatch = line.match(/^(#{1,6})\s+(.*)$/);
      const bqMatch = line.match(/^>\s?(.*)$/);
      if (ulMatch) {
        if (listType !== 'ul') { flushList(); out.push('<ul>'); listType = 'ul'; }
        out.push('<li>' + inline(ulMatch[1]) + '</li>');
      } else if (olMatch) {
        if (listType !== 'ol') { flushList(); out.push('<ol>'); listType = 'ol'; }
        out.push('<li>' + inline(olMatch[1]) + '</li>');
      } else if (hMatch) {
        flushList();
        const lvl = hMatch[1].length;
        out.push(`<h${lvl}>${inline(hMatch[2])}</h${lvl}>`);
      } else if (bqMatch) {
        flushList();
        out.push('<blockquote>' + inline(bqMatch[1]) + '</blockquote>');
      } else if (line.trim() === '') {
        flushList();
      } else if (/^\x02KBGAL\d+\x03$/.test(line.trim())) {
        flushList();
        out.push(line.trim());
      } else {
        flushList();
        out.push('<p>' + inline(line) + '</p>');
      }
    }
    flushList();
    let htmlOut = out.join('\n') || '<p></p>';
    protectedRes.blocks.forEach((b, idx) => {
      htmlOut = htmlOut.replace(`\x02KBGAL${idx}\x03`, b);
    });
    return htmlOut;
  }

  window.markdownToHtmlSync = clientSimpleMarkdown;

  async function markdownToHtml(md) {
    if (!md || !md.trim()) return '<p></p>';
    try {
      const body = new URLSearchParams();
      body.set('md', md);
      const res = await fetch('/admin/markdown_preview.php', {
        method: 'POST',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded; charset=UTF-8' },
        body: body.toString()
      });
      if (res.ok && !res.redirected) {
        const text = await res.text();
        if (text && !/^\s*<!doctype|^\s*<html/i.test(text)) {
          return text;
        }
      }
    } catch (e) {
      console.warn('Server markdown parsing failed:', e);
    }
    return clientSimpleMarkdown(md);
  }

  async function switchEditorMode(newMode) {
    if (newMode === mode) return;
    const prevMode = mode;
    mode = newMode;
    window.currentEditorMode = newMode;

    document.querySelectorAll('.editor-mode-switcher .mode-btn').forEach(btn => {
      btn.classList.toggle('active', btn.dataset.mode === newMode);
    });

    hideImageBubble();
    if (slashMenu) slashMenu.style.display = 'none';
    if (bubbleMenu) bubbleMenu.style.display = 'none';

    let currentHtml = '';
    let currentMd = '';

    if (prevMode === 'wysiwyg') {
      currentHtml = window.pmEditor ? window.pmEditor.getHTML() : (fallbackEditor?.innerHTML || '');
      if (!currentHtml || currentHtml === '<p></p>') {
        const fallback = rawEditor?.value || contentInput?.value || '';
        if (fallback && fallback !== '<p></p>') currentHtml = fallback;
      }
    } else if (prevMode === 'raw') {
      currentHtml = rawEditor ? rawEditor.value : (contentInput?.value || '');
    } else if (prevMode === 'markdown') {
      currentMd = markdownEditor ? markdownEditor.value : (contentInput?.value || '');
    }

    if (newMode === 'wysiwyg') {
      let targetHtml = currentHtml;
      if (prevMode === 'markdown') {
        targetHtml = await markdownToHtml(currentMd);
      }
      if (window.pmEditor) {
        window.pmEditor.commands.setContent(targetHtml || '<p></p>');
        if (pmMount) pmMount.style.display = 'block';
      } else if (fallbackEditor) {
        fallbackEditor.innerHTML = targetHtml || '';
        fallbackEditor.style.display = 'block';
      }
      if (rawEditor) rawEditor.style.display = 'none';
      if (markdownEditor) markdownEditor.style.display = 'none';
      if (contentInput) contentInput.value = targetHtml;
      if (fmtInput) fmtInput.value = 'html';
      updateMetrics(window.pmEditor ? window.pmEditor.getText() : (fallbackEditor?.innerText || ''));

    } else if (newMode === 'raw') {
      let targetHtml = currentHtml;
      if (prevMode === 'markdown') {
        targetHtml = await markdownToHtml(currentMd);
      }
      if (rawEditor) {
        rawEditor.value = targetHtml;
        rawEditor.style.display = 'block';
      }
      if (pmMount) pmMount.style.display = 'none';
      if (fallbackEditor) fallbackEditor.style.display = 'none';
      if (markdownEditor) markdownEditor.style.display = 'none';
      if (contentInput) contentInput.value = targetHtml;
      if (fmtInput) fmtInput.value = 'html';
      updateMetrics(rawEditor ? rawEditor.value : '');

    } else if (newMode === 'markdown') {
      let targetMd = currentMd;
      if (prevMode === 'wysiwyg' || prevMode === 'raw') {
        targetMd = htmlToMarkdown(currentHtml);
      }
      if (markdownEditor) {
        markdownEditor.value = targetMd;
        markdownEditor.style.display = 'block';
      }
      if (pmMount) pmMount.style.display = 'none';
      if (fallbackEditor) fallbackEditor.style.display = 'none';
      if (rawEditor) rawEditor.style.display = 'none';
      if (contentInput) contentInput.value = targetMd;
      if (fmtInput) fmtInput.value = 'markdown';
      updateMetrics(markdownEditor ? markdownEditor.value : '');
    }

    markDirty();
  }

  window.switchEditorMode = switchEditorMode;

  document.querySelectorAll('.editor-mode-switcher .mode-btn').forEach(btn => {
    btn.addEventListener('click', (e) => {
      e.preventDefault();
      switchEditorMode(btn.dataset.mode);
    });
  });

  markdownEditor?.addEventListener('input', () => {
    markDirty();
    updateMetrics(markdownEditor.value);
    if (window.triggerAutosave) window.triggerAutosave();
  });

  rawEditor?.addEventListener('input', () => {
    markDirty();
    updateMetrics(rawEditor.value);
    if (window.triggerAutosave) window.triggerAutosave();
  });

  // 7. FIND & REPLACE (Ctrl+F / Ctrl+H)
  const findInput = document.getElementById('find-input');
  const replaceInput = document.getElementById('replace-input');
  const findCounter = document.getElementById('find-counter');
  const replaceRow = document.getElementById('replace-row');
  let currentMatches = [];
  let currentMatchIdx = -1;

  function clearFindHighlights() {
    const target = pmMount || fallbackEditor;
    if (!target) return;
    target.querySelectorAll('mark.find-match').forEach(m => {
      const text = document.createTextNode(m.textContent);
      m.parentNode.replaceChild(text, m);
    });
    target.normalize();
    currentMatches = [];
    currentMatchIdx = -1;
    if (findCounter) findCounter.textContent = '0/0';
  }

  function performSearch() {
    clearFindHighlights();
    const query = findInput ? findInput.value.trim() : '';
    if (!query) return;

    const target = pmMount || fallbackEditor;
    if (!target) return;

    const walker = document.createTreeWalker(target, NodeFilter.SHOW_TEXT, null, false);
    const nodesToReplace = [];
    let node;
    while ((node = walker.nextNode())) {
      if (node.parentElement && (node.parentElement.tagName === 'SCRIPT' || node.parentElement.tagName === 'STYLE')) continue;
      const val = node.nodeValue;
      if (val.toLowerCase().includes(query.toLowerCase())) {
        nodesToReplace.push(node);
      }
    }

    const qLen = query.length;
    nodesToReplace.forEach(textNode => {
      const val = textNode.nodeValue;
      const lower = val.toLowerCase();
      const qLower = query.toLowerCase();
      const parent = textNode.parentNode;
      if (!parent) return;

      const frag = document.createDocumentFragment();
      let start = 0;
      let pos;
      while ((pos = lower.indexOf(qLower, start)) !== -1) {
        if (pos > start) {
          frag.appendChild(document.createTextNode(val.substring(start, pos)));
        }
        const mark = document.createElement('mark');
        mark.className = 'find-match';
        mark.textContent = val.substring(pos, pos + qLen);
        frag.appendChild(mark);
        currentMatches.push(mark);
        start = pos + qLen;
      }
      if (start < val.length) {
        frag.appendChild(document.createTextNode(val.substring(start)));
      }
      parent.replaceChild(frag, textNode);
    });

    if (currentMatches.length > 0) {
      currentMatchIdx = 0;
      highlightCurrentMatch();
    } else {
      findCounter.textContent = '0/0';
    }
  }

  function highlightCurrentMatch() {
    currentMatches.forEach((m, idx) => {
      m.classList.toggle('current', idx === currentMatchIdx);
    });
    if (currentMatches[currentMatchIdx]) {
      currentMatches[currentMatchIdx].scrollIntoView({ behavior: 'smooth', block: 'center' });
      findCounter.textContent = (currentMatchIdx + 1) + '/' + currentMatches.length;
    }
  }

  function openFindBar(showReplace = false) {
    if (!findBar) return;
    findBar.style.display = 'flex';
    if (replaceRow) replaceRow.style.display = showReplace ? 'flex' : 'none';
    findInput?.focus();
    findInput?.select();
    if (findInput && findInput.value) performSearch();
  }

  function closeFindBar() {
    if (findBar) findBar.style.display = 'none';
    clearFindHighlights();
    if (window.pmEditor) window.pmEditor.commands.focus();
    else if (fallbackEditor) fallbackEditor.focus();
  }

  findInput?.addEventListener('input', performSearch);
  findInput?.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      if (e.shiftKey) {
        if (currentMatches.length) {
          currentMatchIdx = (currentMatchIdx - 1 + currentMatches.length) % currentMatches.length;
          highlightCurrentMatch();
        }
      } else {
        if (currentMatches.length) {
          currentMatchIdx = (currentMatchIdx + 1) % currentMatches.length;
          highlightCurrentMatch();
        }
      }
    } else if (e.key === 'Escape') {
      closeFindBar();
    }
  });

  document.getElementById('find-next-btn')?.addEventListener('click', () => {
    if (currentMatches.length) {
      currentMatchIdx = (currentMatchIdx + 1) % currentMatches.length;
      highlightCurrentMatch();
    }
  });

  document.getElementById('find-prev-btn')?.addEventListener('click', () => {
    if (currentMatches.length) {
      currentMatchIdx = (currentMatchIdx - 1 + currentMatches.length) % currentMatches.length;
      highlightCurrentMatch();
    }
  });

  document.getElementById('find-toggle-replace')?.addEventListener('click', () => {
    if (replaceRow) {
      replaceRow.style.display = replaceRow.style.display === 'none' ? 'flex' : 'none';
    }
  });

  document.getElementById('find-close-btn')?.addEventListener('click', closeFindBar);

  document.getElementById('replace-one-btn')?.addEventListener('click', () => {
    if (currentMatches.length > 0 && currentMatchIdx >= 0) {
      const cur = currentMatches[currentMatchIdx];
      const repl = replaceInput?.value || '';
      const textNode = document.createTextNode(repl);
      cur.parentNode.replaceChild(textNode, cur);
      performSearch();
      markDirty();
    }
  });

  document.getElementById('replace-all-btn')?.addEventListener('click', () => {
    const repl = replaceInput?.value || '';
    currentMatches.forEach(m => {
      const textNode = document.createTextNode(repl);
      m.parentNode.replaceChild(textNode, m);
    });
    clearFindHighlights();
    performSearch();
    markDirty();
  });

  window.addEventListener('keydown', (e) => {
    if ((e.ctrlKey || e.metaKey) && (e.key === 'f' || e.key === 'F')) {
      e.preventDefault();
      openFindBar(false);
    } else if ((e.ctrlKey || e.metaKey) && (e.key === 'h' || e.key === 'H')) {
      e.preventDefault();
      openFindBar(true);
    } else if (e.key === 'Escape' && findBar && findBar.style.display !== 'none') {
      closeFindBar();
    }
  });

  // 8. DESK SHEET CLICK-TO-FOCUS (Only when clicking empty space below the article)
  const deskSheet = document.querySelector('.desk-sheet');
  if (deskSheet) {
    deskSheet.addEventListener('click', (e) => {
      if (e.target === deskSheet || e.target.classList.contains('desk-canvas-wrap')) {
        // Never hijack or teleport cursor if user is selecting text
        const winSel = window.getSelection();
        if (winSel && winSel.toString().length > 0) return;
        if (window.pmEditor && !window.pmEditor.state.selection.empty) return;

        // Only focus at the end if the click happened strictly BELOW the editor's content bounding box
        const mount = document.getElementById('prosemirror-mount');
        const activeContainer = (mount && mount.style.display !== 'none') ? mount : fallbackEditor;
        if (activeContainer) {
          const rect = activeContainer.getBoundingClientRect();
          if (e.clientY <= rect.bottom) {
            // Clicked beside or above existing content, do not jump to end
            return;
          }
        }

        if (window.pmEditor) {
          window.pmEditor.commands.focus('end');
        } else if (fallbackEditor) {
          fallbackEditor.focus();
        }
      }
    });
  }
})();

// ── Submit sync ────────────────────────────────────────────────────────────
document.getElementById('editor-form').addEventListener('submit', function(e) {
  console.log('Form submission started, mode:', mode);
  
  // Prevent double submission
  if (this.classList.contains('submitting')) {
    e.preventDefault();
    console.log('Prevented double submission');
    return;
  }
  
  // Always sync content before submission
  syncContentBeforeSave();

  // Ensure any pending text in tag or category input is captured
  const tagIn = document.getElementById('tag-input');
  const tagHid = document.getElementById('tag-hidden');
  if (tagIn && tagHid && tagIn.value.trim()) {
    const curTags = tagHid.value.split(',').map(v => v.trim()).filter(Boolean);
    const toAdd = tagIn.value.trim();
    if (!curTags.includes(toAdd)) {
      curTags.push(toAdd);
      tagHid.value = curTags.join(', ');
    }
    tagIn.value = '';
  }
  const catIn = document.getElementById('cat-input');
  const catHid = document.getElementById('cat-hidden');
  if (catIn && catHid && catIn.value.trim()) {
    const curCats = catHid.value.split(',').map(v => v.trim()).filter(Boolean);
    const toAdd = catIn.value.trim();
    if (!curCats.includes(toAdd)) {
      curCats.push(toAdd);
      catHid.value = curCats.join(', ');
    }
    catIn.value = '';
  }
  
  // Verify content was captured
  const capturedContent = contentInput.value;
  console.log('Captured content length:', capturedContent.length);
  
  if (capturedContent.length === 0) {
    console.warn('Warning: Empty content captured!');
  }
  
  // Add a small delay to ensure content is captured
  setTimeout(() => {
    this.classList.add('submitting');
    console.log('Form marked as submitting');
  }, 100);
});

// ── Autosave ──────────────────────────────────────────────────────────────
const AUTOSAVE_KEY  = 'kutblog_autosave_' + KUTBLOG_EDITOR.type + '_' + (KUTBLOG_EDITOR.slug || 'new');
const AUTOSAVE_URL  = '/admin/autosave.php';
const AUTOSAVE_CSRF = KUTBLOG_EDITOR.csrf;

let autosaveSlug    = KUTBLOG_EDITOR.slug;
let lastSavedHash   = null;
let serverSyncTimer = null;

const autosaveBar = document.createElement('div');
autosaveBar.id = 'autosave-bar';
autosaveBar.style.cssText = [
  'position:fixed','bottom:1rem','left:50%','transform:translateX(-50%)',
  'background:var(--surface2)','border:1px solid var(--border2)',
  'color:var(--muted)','font-size:0.72rem','padding:0.3rem 0.85rem',
  'border-radius:20px','z-index:8000','opacity:0','transition:opacity 0.3s',
  'pointer-events:none','font-family:inherit',
].join(';');
document.body.appendChild(autosaveBar);

function showAutosaveMsg(msg, color) {
  autosaveBar.textContent = msg;
  autosaveBar.style.color = color || 'var(--muted)';
  autosaveBar.style.opacity = '1';
  clearTimeout(autosaveBar._t);
  autosaveBar._t = setTimeout(() => autosaveBar.style.opacity = '0', 3000);
}

function getCurrentContent() {
  const curMode = window.currentEditorMode || mode;
  if (curMode === 'markdown') {
    const mdEd = document.getElementById('markdown-editor');
    return mdEd ? mdEd.value : '';
  }
  if (curMode === 'raw') {
    const rawEd = document.getElementById('raw-editor');
    return rawEd ? rawEd.value : '';
  }
  if (window.pmEditor) {
    return window.pmEditor.getHTML();
  }
  const editor = document.getElementById('editor');
  return editor ? editor.innerHTML : (contentInput ? contentInput.value : '');
}

function getFormData() {
  const curMode = window.currentEditorMode || mode;
  const titleEl = document.getElementById('post-title');
  return {
    title:          titleEl ? titleEl.value.trim() : '',
    content:        getCurrentContent(),
    content_format: curMode === 'markdown' ? 'markdown' : 'html',
    excerpt:        document.querySelector('[name="excerpt"]')?.value || '',
    categories:     document.getElementById('cat-hidden')?.value || '',
    tags:           document.getElementById('tag-hidden')?.value || '',
    featured_image: document.getElementById('featured_image_input')?.value || '',
    mastodon_url:   document.querySelector('[name="mastodon_url"]')?.value || '',
    kutpod_url:     document.querySelector('[name="kutpod_url"]')?.value || '',
    series_id:      document.getElementById('series-select')?.value || '',
  };
}

function simpleHash(str) {
  let h = 0;
  for (let i = 0; i < str.length; i++) h = Math.imul(31, h) + str.charCodeAt(i) | 0;
  return h;
}

let localSaveTimer = null;
function scheduleLocalSave() {
  clearTimeout(localSaveTimer);
  localSaveTimer = setTimeout(() => {
    try {
      const data = getFormData();
      if (!data.title && !data.content) return;
      localStorage.setItem(AUTOSAVE_KEY, JSON.stringify({
        ...data,
        slug: autosaveSlug,
        savedAt: Date.now(),
      }));
    } catch(e) {}
  }, 1000);
}

let serverSyncDebounce = null;
function scheduleServerSync(delay = 3500) {
  clearTimeout(serverSyncDebounce);
  serverSyncDebounce = setTimeout(() => {
    syncToServer();
  }, delay);
}

window.triggerAutosave = function() {
  scheduleLocalSave();
  scheduleServerSync(3500);
};

async function syncToServer() {
  const data = getFormData();
  // Don't autosave if both title and content are empty
  if (!data.title && (!data.content || data.content === '<p></p>' || data.content === '')) return;

  const hash = simpleHash(data.title + '|' + data.content + '|' + data.excerpt + '|' + data.categories + '|' + data.tags + '|' + data.featured_image);
  if (hash === lastSavedHash) return;

  try {
    const fd = new FormData();
    const csrfVal = document.querySelector('input[name="csrf"]')?.value || AUTOSAVE_CSRF;
    fd.append('csrf',           csrfVal);
    fd.append('type',           KUTBLOG_EDITOR.type);
    fd.append('slug',           autosaveSlug || '');
    fd.append('title',          data.title || 'Borrador sin título');
    fd.append('content',        data.content);
    fd.append('content_format', data.content_format);
    fd.append('excerpt',        data.excerpt);
    fd.append('categories',     data.categories);
    fd.append('tags',           data.tags);
    fd.append('featured_image', data.featured_image);
    fd.append('mastodon_url',   data.mastodon_url);
    fd.append('kutpod_url',     data.kutpod_url);
    if (data.series_id !== undefined) fd.append('series_id', data.series_id);

    const res  = await fetch(AUTOSAVE_URL, { method: 'POST', body: fd });
    const json = await res.json();

    if (json.ok) {
      lastSavedHash = hash;
      if (json.new && json.slug && !autosaveSlug) {
        autosaveSlug = json.slug;
        const url = new URL(location.href);
        url.searchParams.set('slug', json.slug);
        history.replaceState({}, '', url);

        const customSlugInput = document.getElementById('custom-slug');
        if (customSlugInput && !customSlugInput.value) {
          customSlugInput.value = json.slug;
        }
      }
      showAutosaveMsg('✓ Borrador guardado automáticamente', 'var(--green)');
      try { localStorage.removeItem(AUTOSAVE_KEY); } catch(e) {}
      
      // Update the hidden form fields to keep them in sync
      if (contentInput) contentInput.value = data.content;
      const edHidden = document.getElementById('editor-hidden');
      if (edHidden) edHidden.value = data.content;
      if (fmtInput) fmtInput.value = data.content_format;
      
      console.log('Autosave completed, content synced');
    } else {
      console.warn('Autosave error response:', json);
    }
  } catch(e) {
    console.error('Autosave error:', e);
  }
}

serverSyncTimer = setInterval(syncToServer, 30000);

[rawEditor, document.getElementById('editor')].forEach(el => {
  el?.addEventListener('input', () => window.triggerAutosave && window.triggerAutosave());
});
document.getElementById('post-title')?.addEventListener('input', () => window.triggerAutosave && window.triggerAutosave());
document.querySelector('[name="excerpt"]')?.addEventListener('input', () => window.triggerAutosave && window.triggerAutosave());
document.getElementById('cat-hidden')?.addEventListener('change', () => window.triggerAutosave && window.triggerAutosave());
document.getElementById('tag-hidden')?.addEventListener('change', () => window.triggerAutosave && window.triggerAutosave());
document.getElementById('series-select')?.addEventListener('change', () => window.triggerAutosave && window.triggerAutosave());
document.getElementById('featured_image_input')?.addEventListener('input', () => window.triggerAutosave && window.triggerAutosave());

document.getElementById('editor-form')?.addEventListener('submit', () => {
  try { localStorage.removeItem(AUTOSAVE_KEY); } catch(e) {}
  clearInterval(serverSyncTimer);
  clearTimeout(serverSyncDebounce);
  lastSavedHash = null;
}, true);

// Function to sync content before save
function syncContentBeforeSave() {
  const curMode = window.currentEditorMode || mode;
  const contentInput = document.getElementById('content-input');
  const fmtInput = document.getElementById('content-format-input');
  const edHid = document.getElementById('editor-hidden');

  if (curMode === 'markdown') {
    const mdEd = document.getElementById('markdown-editor');
    const mdContent = mdEd ? mdEd.value : '';
    if (contentInput) contentInput.value = mdContent;
    if (fmtInput) fmtInput.value = 'markdown';
    if (edHid) edHid.value = mdContent;
    return;
  }

  if (curMode === 'raw') {
    const rawEd = document.getElementById('raw-editor');
    const rawContent = rawEd ? rawEd.value : '';
    if (contentInput) contentInput.value = rawContent;
    if (fmtInput) fmtInput.value = 'html';
    if (edHid) edHid.value = rawContent;
    return;
  }

  // WYSIWYG
  let htmlContent = '';
  if (window.pmEditor) {
    htmlContent = window.pmEditor.getHTML();
  } else {
    const editor = document.getElementById('editor');
    htmlContent = editor ? editor.innerHTML : '';
  }
  if (contentInput) contentInput.value = htmlContent;
  if (fmtInput) fmtInput.value = 'html';
  if (edHid) edHid.value = htmlContent;
}

function switchMode(newMode) {
  if (window.switchEditorMode) {
    window.switchEditorMode(newMode === 'visual' ? 'wysiwyg' : newMode);
  }
}

// ── HTML Editor Toolbar ──────────────────────────────────────────────────
// Función para manejar el dropdown de formatos (HTML mode)
function formatBlock(tag) {
  const editor = document.getElementById('editor');
  if (mode !== 'visual' || !editor) return;
  
  editor.focus();
  document.execCommand('formatBlock', false, tag);
}

function exec(cmd, val = null) {
  if (mode !== 'visual') return;
  const editor = document.getElementById('editor');
  editor.focus();
  
  // Special handling for strikethrough to ensure it works properly
  if (cmd === 'strikeThrough') {
    execStrikeThrough();
    return;
  }
  
  // Special handling for horizontal rule
  if (cmd === 'insertHorizontalRule') {
    document.execCommand('insertHTML', false, '<hr>');
    return;
  }
  
  // Use normal execCommand for other commands
  document.execCommand(cmd, false, val);
}

function execStrikeThrough() {
  if (mode !== 'visual') return;
  const editor = document.getElementById('editor');
  editor.focus();

  const selection = window.getSelection();
  if (selection.rangeCount === 0) return;

  const range = selection.getRangeAt(0);
  const ancestor = range.commonAncestorContainer;

  let delElement = ancestor.nodeType === 3 ? ancestor.parentElement : ancestor;
  let foundDel = null;

  while (delElement && delElement !== editor) {
    if (delElement.tagName === 'DEL' || delElement.tagName === 'S' || delElement.tagName === 'STRIKE') {
      foundDel = delElement;
      break;
    }
    delElement = delElement.parentElement;
  }

  if (foundDel) {
    const newRange = document.createRange();
    newRange.selectNode(foundDel);
    selection.removeAllRanges();
    selection.addRange(newRange);
    document.execCommand('insertHTML', false, foundDel.innerHTML);
  } else {
    const selectedText = range.toString();
    if (selectedText) {
      const div = document.createElement('div');
      div.appendChild(range.cloneContents());
      document.execCommand('insertHTML', false, `<del>${div.innerHTML}</del>`);
    } else {
      document.execCommand('insertHTML', false, '<del>texto tachado</del>');
    }
  }

  editor.dispatchEvent(new Event('input'));
}

function insertLink() {
  const url = prompt('URL del enlace:');
  if (url) {
    const editor = document.getElementById('editor');
    editor.focus();
    document.execCommand('createLink', false, url);
  }
}

function insertImage(callback) {
  openImageInsertModal(callback);
}


function insertAudio() {
  const url = prompt('URL del audio (MP3, OGG, WAV, etc.):');
  if (url) {
    const editor = document.getElementById('editor');
    editor.focus();
    document.execCommand('insertHTML', false, `<div class="media-audio"><audio controls src="${url}" style="width:100%;"></audio></div>`);
  }
}

function insertVideo() {
  const url = prompt('URL del video:');
  if (url) {
    const editor = document.getElementById('editor');
    editor.focus();
    document.execCommand('insertHTML', false, `<video controls src="${url}" style="max-width:100%;"></video>`);
  }
}

// Connect toolbar buttons
function setupToolbarButtons() {
  // Font size buttons
  const fontSizeUp = document.getElementById('font-size-up');
  if (fontSizeUp) {
    fontSizeUp.addEventListener('click', e => {
      e.preventDefault();
      applyEditorFontSize(editorFontSize + 1);
    });
  }

  const fontSizeDown = document.getElementById('font-size-down');
  if (fontSizeDown) {
    fontSizeDown.addEventListener('click', e => {
      e.preventDefault();
      applyEditorFontSize(editorFontSize - 1);
    });
  }

  // Preview button
  const previewBtn = document.getElementById('preview-btn');
  if (previewBtn) {
    previewBtn.addEventListener('click', e => {
      e.preventDefault();
      openPreview();
    });
  }

  // Focus button
  const focusBtn = document.getElementById('focus-btn');
  if (focusBtn) {
    focusBtn.addEventListener('click', e => {
      e.preventDefault();
      toggleFocus();
    });
  }
}

// Initialize toolbar buttons when the page loads
document.addEventListener('DOMContentLoaded', function() {
  setupToolbarButtons();
  
  // Also set up mode switchers
  document.getElementById('switch-visual')?.addEventListener('click', () => switchMode('visual'));
  document.getElementById('switch-raw')?.addEventListener('click', () => switchMode('raw'));
  
  // Update hidden textarea before form submission for all buttons
  const form = document.getElementById('editor-form');
  const draftBtn = form.querySelector('button[name="status"][value="draft"]');
  const publishBtn = document.getElementById('publish-btn');
  
  if (draftBtn) {
    draftBtn.addEventListener('click', function(e) {
      // Sync content before saving
      syncContentBeforeSave();
    });
  }
  
  if (publishBtn) {
    publishBtn.addEventListener('click', function(e) {
      // Sync content before saving
      syncContentBeforeSave();
    });
  }
  
  // Also update the form submit handler to be more robust
  form.addEventListener('submit', function(e) {
    // Sync content one more time before submission
    syncContentBeforeSave();
  });
});


// ── Slug from title ────────────────────────────────────────────────────────
titleInput.addEventListener('input', () => {
  if (!slugManuallySet) {
    slugInput.value = titleInput.value
      .toLowerCase()
      .normalize('NFD').replace(/[\u0300-\u036f]/g, '')
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '');
  }
});
slugInput.addEventListener('input', () => { slugManuallySet = true; });

// ── Segmented status controller (quireINK style) ────────────────────────
function updateStatusUI(val) {
  const statusSelect = document.getElementById('status-select');
  if (statusSelect) statusSelect.value = val;
  
  document.querySelectorAll('.sheet-seg-item').forEach(item => {
    const r = item.querySelector('input[type="radio"]');
    if (r && r.value === val) {
      item.classList.add('active');
      r.checked = true;
    } else {
      item.classList.remove('active');
    }
  });
  
  const statusLabels = { 'published': 'Publicado', 'scheduled': 'Programado', 'draft': 'Borrador' };
  const statusClasses = { 'published': 'pub', 'scheduled': 'scheduled', 'draft': 'draft' };
  
  const pillHeader = document.getElementById('sheet-header-pill');
  if (pillHeader) {
    pillHeader.className = 'sheet-status-pill ' + (statusClasses[val] || 'draft');
    pillHeader.textContent = statusLabels[val] || 'Borrador';
  }
  const pillDesk = document.getElementById('desk-status-pill');
  if (pillDesk) {
    pillDesk.className = 'sheet-status-pill ' + (statusClasses[val] || 'draft');
    pillDesk.textContent = statusLabels[val] || 'Borrador';
  }
}

document.querySelectorAll('input[name="status_radio"]').forEach(radio => {
  radio.addEventListener('change', function() {
    updateStatusUI(this.value);
  });
});

// ── Date picker & auto-scheduling ─────────────────────────────────────────
const postCreatedAtInput = document.getElementById('post-created-at');
const btnSetNow = document.getElementById('btn-set-now');
const dateHint = document.getElementById('date-hint');

if (btnSetNow && postCreatedAtInput) {
  btnSetNow.addEventListener('click', () => {
    const now = new Date();
    now.setMinutes(now.getMinutes() - now.getTimezoneOffset());
    postCreatedAtInput.value = now.toISOString().slice(0, 16);
    if (dateHint) dateHint.textContent = 'Fecha fijada a la hora actual.';
    const curStatus = document.getElementById('status-select')?.value;
    if (curStatus === 'scheduled') {
      updateStatusUI('published');
    }
  });
}

if (postCreatedAtInput) {
  postCreatedAtInput.addEventListener('change', function() {
    const chosenTime = new Date(this.value).getTime();
    const nowTime = Date.now();
    const curStatus = document.getElementById('status-select')?.value;
    if (chosenTime > nowTime) {
      if (curStatus !== 'draft') {
        updateStatusUI('scheduled');
      }
      if (dateHint) dateHint.innerHTML = '<span style="color:#3b82f6">📅 Fecha futura: el artículo se programará para publicarse automáticamente en este momento.</span>';
    } else {
      if (curStatus === 'scheduled') {
        updateStatusUI('published');
      }
      if (dateHint) dateHint.textContent = 'Modifica la fecha para retroceder la publicación o fijar una fecha futura para programarla.';
    }
  });
}

// ── Excerpt character counter ──────────────────────────────────────────────
const excerptArea = document.getElementById('post-excerpt');
const excerptCount = document.getElementById('excerpt-counter');
if (excerptArea && excerptCount) {
  excerptArea.addEventListener('input', () => {
    excerptCount.textContent = `${excerptArea.value.length}/200`;
  });
}

// ── Featured image preview & drop (Picture slot) ───────────────────────────
const featEmpty = document.getElementById('featured-empty-slot');
const featDropBtn = document.getElementById('feat-drop-btn');

function updateFeaturedPreviewState(url) {
  const preview = document.getElementById('featured-preview');
  const img = document.getElementById('featured-img');
  url = (url || '').trim();
  if (url) {
    if (url.startsWith('/media/covers/') && window.KUTPOD_INSTANCE_URL) {
      img.src = window.KUTPOD_INSTANCE_URL.replace(/\/+$/, '') + url;
    } else {
      img.src = url;
    }
    if (preview) preview.style.display = '';
    if (featEmpty) featEmpty.style.display = 'none';
    if (featDropBtn) featDropBtn.style.display = '';
  } else {
    if (preview) preview.style.display = 'none';
    if (featEmpty) featEmpty.style.display = '';
    if (featDropBtn) featDropBtn.style.display = 'none';
  }
}

document.getElementById('featured_image_input')?.addEventListener('input', function() {
  updateFeaturedPreviewState(this.value);
});

featDropBtn?.addEventListener('click', function() {
  const input = document.getElementById('featured_image_input');
  if (input) input.value = '';
  updateFeaturedPreviewState('');
});

// Quick tag suggestions click
document.querySelectorAll('.tag-quick-sug').forEach(btn => {
  btn.addEventListener('click', function() {
    const term = this.textContent.replace(/^\+\s*/, '').trim();
    const tagInput = document.getElementById('tag-input');
    if (tagInput && term) {
      tagInput.value = term;
      const enterEvt = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true });
      tagInput.dispatchEvent(enterEvt);
    }
  });
});

function escHtml(s) {
  return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;').replace(/'/g,'&#039;');
}

// ── Tag/Category chip input ───────────────────────────────────────────────
function initTagInput(inputId, chipsId, hiddenId, suggestionsId) {
  const input    = document.getElementById(inputId);
  const chips    = document.getElementById(chipsId);
  const hidden   = document.getElementById(hiddenId);
  const sugArea  = document.getElementById(suggestionsId);
  if (!input || !chips || !hidden) return;

  const initialValues = hidden.value.split(',').map(v => v.trim()).filter(Boolean);
  let values = [];

  function updateHidden() {
    hidden.value = values.join(', ');
  }

  function addChip(val) {
    val = (val || '').replace(/^\+\s*/, '').trim();
    if (!val || values.includes(val)) return;
    values.push(val);
    updateHidden();

    const chip = document.createElement('span');
    chip.className = 'tag-chip';
    chip.innerHTML = `${escHtml(val)}<button type="button" title="Eliminar">×</button>`;
    chip.querySelector('button').addEventListener('click', () => {
      values = values.filter(v => v !== val);
      chip.remove();
      updateHidden();
      if (sugArea) {
        sugArea.querySelectorAll('.tag-sug').forEach(s => {
          const sVal = (s.dataset.val || s.textContent).replace(/^\+\s*/, '').trim();
          if (sVal === val) s.classList.remove('used');
        });
      }
    });
    chips.appendChild(chip);

    if (sugArea) {
      sugArea.querySelectorAll('.tag-sug').forEach(s => {
        const sVal = (s.dataset.val || s.textContent).replace(/^\+\s*/, '').trim();
        if (sVal === val) s.classList.add('used');
      });
    }
  }

  // Populate initial values
  initialValues.forEach(v => addChip(v));

  input.addEventListener('keydown', e => {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault();
      addChip(input.value);
      input.value = '';
    } else if (e.key === 'Backspace' && !input.value && values.length) {
      const last = chips.lastElementChild;
      if (last) {
        const removed = values.pop();
        last.remove();
        updateHidden();
        if (sugArea && removed) {
          sugArea.querySelectorAll('.tag-sug').forEach(s => {
            const sVal = (s.dataset.val || s.textContent).replace(/^\+\s*/, '').trim();
            if (sVal === removed) s.classList.remove('used');
          });
        }
      }
    }
  });

  input.addEventListener('blur', () => {
    if (input.value.trim()) { addChip(input.value); input.value = ''; }
  });

  document.getElementById(chipsId.replace('-chips','-wrap'))
    ?.addEventListener('click', () => input.focus());

  if (sugArea) {
    sugArea.querySelectorAll('.tag-sug').forEach(sug => {
      const sVal = (sug.dataset.val || sug.textContent).replace(/^\+\s*/, '').trim();
      if (values.includes(sVal)) sug.classList.add('used');
      sug.addEventListener('click', () => {
        addChip(sVal);
        input.focus();
      });
    });
  }
}

initTagInput('cat-input', 'cat-chips', 'cat-hidden', 'cat-suggestions');

// ── Tags autocomplete ─────────────────────────────────────────────────────
(function() {
  const input      = document.getElementById('tag-input');
  const chips      = document.getElementById('tag-chips');
  const hidden     = document.getElementById('tag-hidden');
  const dropdown   = document.getElementById('tag-dropdown');
  const dropList   = document.getElementById('tag-dropdown-list');
  const dataEl     = document.getElementById('all-tags-data');
  if (!input || !chips || !hidden) return;

  const allTags = dataEl
    ? Array.from(dataEl.querySelectorAll('span')).map(s => s.textContent.trim()).filter(Boolean)
    : [];

  const initialValues = hidden.value.split(',').map(v => v.trim()).filter(Boolean);
  let values = [];
  let focusedIdx = -1;

  function updateHidden() { hidden.value = values.join(', '); }

  function addChip(val) {
    val = val.trim();
    if (!val || values.includes(val)) return;
    values.push(val);
    updateHidden();

    const chip = document.createElement('span');
    chip.className = 'tag-chip';
    chip.innerHTML = escHtml(val) + '<button type="button" title="Eliminar">×</button>';
    chip.querySelector('button').addEventListener('click', () => {
      values = values.filter(v => v !== val);
      chip.remove();
      updateHidden();
    });
    chips.appendChild(chip);
  }

  // Populate initial tags from saved draft / article
  initialValues.forEach(v => addChip(v));

  function showDropdown(query) {
    const q = query.toLowerCase().trim();
    if (!q) { hideDropdown(); return; }

    const matches = allTags
      .filter(t => t.toLowerCase().includes(q) && !values.includes(t))
      .slice(0, 12);

    dropList.innerHTML = '';
    focusedIdx = -1;

    if (!matches.length) {
      dropList.innerHTML = '<div class="tag-dropdown-empty">Presiona Enter para añadir "' + escHtml(query) + '"</div>';
    } else {
      matches.forEach((tag, i) => {
        const item = document.createElement('div');
        item.className = 'tag-dropdown-item';
        item.innerHTML = escHtml(tag);
        item.addEventListener('mousedown', e => {
          e.preventDefault();
          addChip(tag);
          input.value = '';
          hideDropdown();
          input.focus();
        });
        dropList.appendChild(item);
      });
    }
    dropdown.style.display = 'block';
  }

  function hideDropdown() {
    dropdown.style.display = 'none';
    focusedIdx = -1;
  }

  function moveFocus(dir) {
    const items = dropList.querySelectorAll('.tag-dropdown-item');
    if (!items.length) return;
    items[focusedIdx]?.classList.remove('focused');
    focusedIdx = Math.max(0, Math.min(focusedIdx + dir, items.length - 1));
    items[focusedIdx]?.classList.add('focused');
    items[focusedIdx]?.scrollIntoView({ block: 'nearest' });
  }

  input.addEventListener('input', () => showDropdown(input.value));
  input.addEventListener('focus', () => { if (input.value) showDropdown(input.value); });
  input.addEventListener('blur', () => {
    if (input.value.trim()) {
      addChip(input.value);
      input.value = '';
    }
    setTimeout(hideDropdown, 150);
  });

  input.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown') { e.preventDefault(); moveFocus(1); return; }
    if (e.key === 'ArrowUp')   { e.preventDefault(); moveFocus(-1); return; }
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault();
      const focused = dropList.querySelector('.tag-dropdown-item.focused');
      if (focused) {
        addChip(focused.textContent);
      } else {
        addChip(input.value);
      }
      input.value = '';
      hideDropdown();
      return;
    }
    if (e.key === 'Backspace' && !input.value && values.length) {
      values.pop();
      chips.lastElementChild?.remove();
      updateHidden();
    }
    if (e.key === 'Escape') hideDropdown();
  });

  document.getElementById('tag-wrap')?.addEventListener('click', () => input.focus());
})();

// ── Featured image upload ─────────────────────────────────────────────────
const featUpload   = document.getElementById('feat-upload');
const featInput    = document.getElementById('featured_image_input');
const featProgress = document.getElementById('feat-upload-progress');

if (featUpload) {
  featUpload.addEventListener('change', async () => {
    const file = featUpload.files[0];
    if (!file) return;
    featProgress.textContent = 'Subiendo…';
    featProgress.style.display = '';

    const fd = new FormData();
    fd.append('upload', file);
    fd.append('csrf', KUTBLOG_EDITOR.csrf);

    try {
      const res  = await fetch('/admin/upload_media.php', { method: 'POST', body: fd });
      const data = await res.json();
      if (data.url) {
        featInput.value = data.url;
        updateFeaturedPreviewState(data.url);
        featProgress.textContent = '✓ Subida correctamente';
        setTimeout(() => featProgress.style.display = 'none', 2000);
      } else {
        featProgress.textContent = '⚠ Error: ' + (data.error || 'desconocido');
      }
    } catch(e) {
      featProgress.textContent = '⚠ Error al subir';
    }
  });
}

// ── Editor font size ──────────────────────────────────────────────────────
const FONT_SIZE_KEY = 'kutblog_editor_font_size';
const FONT_MIN = 12, FONT_MAX = 28, FONT_STEP = 1;
let editorFontSize = parseInt(localStorage.getItem(FONT_SIZE_KEY) || localStorage.getItem('brisa_editor_font_size') || '16', 10);

function applyEditorFontSize(size) {
  editorFontSize = Math.min(FONT_MAX, Math.max(FONT_MIN, size));
  
  // Apply to both editors
  const visualEditor = document.getElementById('editor');
  const rawEditor = document.getElementById('raw-editor');
  
  if (visualEditor) visualEditor.style.fontSize = editorFontSize + 'px';
  if (rawEditor) rawEditor.style.fontSize = editorFontSize + 'px';
  
  // Update the label
  const label = document.getElementById('font-size-label');
  if (label) label.textContent = editorFontSize;
  
  localStorage.setItem(FONT_SIZE_KEY, editorFontSize);
}

// Update event listeners to handle both sets of buttons
document.getElementById('font-size-up')?.addEventListener('click', () => applyEditorFontSize(editorFontSize + FONT_STEP));
document.getElementById('font-size-down')?.addEventListener('click', () => applyEditorFontSize(editorFontSize - FONT_STEP));

// Initialize font size on page load
applyEditorFontSize(editorFontSize);

// ── Article Preview ───────────────────────────────────────────────────────
const postSlug     = KUTBLOG_EDITOR.slug;
const postType     = KUTBLOG_EDITOR.type;
const siteBase     = KUTBLOG_EDITOR.baseUrl;

function openPreview() {
  if (typeof window.hideImageBubble === 'function') {
    window.hideImageBubble();
  } else {
    const ibm = document.getElementById('image-bubble-menu');
    if (ibm) {
      ibm.classList.remove('is-active');
      ibm.style.setProperty('display', 'none', 'important');
    }
  }
  const adminBase = siteBase + '/admin';
  
  // Get current content (send raw markdown as-is so server goldmark renders lists/tables/code)
  let content = getCurrentContent();
  const curMode = window.currentEditorMode || mode;
  
  const title   = document.getElementById('post-title').value || '(Sin título)';
  const excerpt = document.querySelector('[name="excerpt"]')?.value || '';
  const status  = document.getElementById('status-select')?.value || 'draft';
  
  // Submit live editor content via POST so unsaved changes appear immediately in preview
  const f = document.createElement('form');
  f.method = 'POST';
  f.target = '_blank';
  f.action = adminBase + '/preview.php?type=' + encodeURIComponent(postType)
    + (postSlug ? '&slug=' + encodeURIComponent(postSlug) : '')
    + '&t=' + Date.now();
  const addField = (k, v) => {
    const inp = document.createElement('input');
    inp.type = 'hidden';
    inp.name = k;
    inp.value = v;
    f.appendChild(inp);
  };
  addField('title', title);
  addField('content', content);
  addField('excerpt', excerpt);
  addField('status', status);
  if (window.KUTBLOG_EDITOR && window.KUTBLOG_EDITOR.csrf) {
    addField('csrf', window.KUTBLOG_EDITOR.csrf);
  }
  document.body.appendChild(f);
  f.submit();
  document.body.removeChild(f);
  return;
  
  // For unsaved posts, create a temporary preview
  const accent  = getComputedStyle(document.documentElement).getPropertyValue('--accent').trim() || '#e05c1a';
  
  const html = `<!DOCTYPE html><html lang="es"><head>
<meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Vista previa — ${title.replace(/</g,'&lt;').replace(/>/g,'&gt;')}</title>
<link href="/assets/fonts.css" rel="stylesheet">
<style>
*,*::before,*::after{box-sizing:border-box;margin:0;padding:0}
body{background:#f1f1f1;color:#1a1a1a;font-family:'Roboto',sans-serif;font-size:16px;line-height:1.5;padding:2rem 1rem}
.banner{position:sticky;top:0;background:#f59e0b;color:#000;font-weight:700;font-size:0.78rem;text-align:center;padding:0.4rem 1rem;margin:-2rem -1rem 2rem;letter-spacing:0.04em}
.wrap{max-width:780px;margin:0 auto;background:#fff;border:1px solid #e0e0e0;padding:2rem}
h1{font-family:'Roboto Condensed',sans-serif;font-size:clamp(1.5rem,4vw,2.2rem);font-weight:700;margin-bottom:1rem;line-height:1.2}
.excerpt{color:#555;font-size:1.05rem;margin-bottom:1.5rem;padding-bottom:1.5rem;border-bottom:1px solid #e0e0e0;font-style:italic}
.prose{font-size:1rem;line-height:1.8;color:#444}
.prose h2{font-family:'Roboto Condensed',sans-serif;font-size:1.4rem;font-weight:700;color:#1a1a1a;margin:2rem 0 0.75rem;border-bottom:2px solid ${accent};padding-bottom:0.3rem;text-transform:uppercase}
.prose h3{font-family:'Roboto Condensed',sans-serif;font-size:1.15rem;font-weight:700;color:#1a1a1a;margin:1.5rem 0 0.5rem}
.prose p{margin-bottom:1.25rem}
.prose a{color:${accent}}
.prose strong{color:#1a1a1a;font-weight:700}
.prose blockquote{border-left:3px solid ${accent};background:#f9f9f9;padding:0.75rem 1.25rem;margin:1.5rem 0;color:#555;font-style:italic}
.prose pre{background:#1e1e2e;color:#cdd6f4;border-radius:4px;padding:1rem;overflow-x:auto;font-size:0.875rem;margin:1.5rem 0}
.prose code{background:#f0f0f0;border:1px solid #e0e0e0;padding:.1rem .4rem;border-radius:3px;font-size:.875em;color:#c7254e}
.prose pre code{background:none;border:none;padding:0;color:inherit}
.prose ul,.prose ol{padding-left:1.75rem;margin-bottom:1.25rem}
.prose li{margin-bottom:.35rem}
.prose img{max-width:100%;border-radius:4px;margin:1.5rem 0;display:block}
.prose hr{border:none;border-top:1px solid #e0e0e0;margin:2rem 0}
.yt-embed{position:relative;padding-bottom:56.25%;height:0;overflow:hidden;margin:1.5rem 0}
.yt-embed iframe{position:absolute;top:0;left:0;width:100%;height:100%;border:none}
.media-audio{margin:1.5rem 0;background:#f5f5f5;border:1px solid #e0e0e0;border-left:3px solid ${accent};border-radius:8px;padding:1rem 1.25rem;display:flex;align-items:center;gap:.75rem}
.media-audio::before{content:"🎵";font-size:1.5rem;flex-shrink:0}
.media-audio audio{width:100%;height:36px}
.media-video{margin:1.5rem 0;border-radius:8px;overflow:hidden;background:#000;line-height:0}
.media-video video{width:100%;display:block}
</style></head><body>
<div class="banner">👁 VISTA PREVIA — ${status === 'draft' ? 'BORRADOR' : 'PUBLICADO'} — guarda el artículo para ver la vista previa con el tema activo del sitio</div>
<div class="wrap">
  <h1>${title.replace(/</g,'&lt;').replace(/>/g,'&gt;')}</h1>
  ${excerpt ? '<p class="excerpt">' + excerpt.replace(/</g,'&lt;').replace(/>/g,'&gt;') + '</p>' : ''}
  <div class="prose">${content}</div>
</div>
</body></html>`;

  const blob = new Blob([html], { type: 'text/html' });
  const url  = URL.createObjectURL(blob);
  const tab  = window.open(url, '_blank');
  if (tab) {
    tab.addEventListener('load', () => URL.revokeObjectURL(url), { once: true });
  } else {
    setTimeout(() => URL.revokeObjectURL(url), 30000);
  }
}

// ── More toolbar dropdown ────────────────────────────────────────────────
function setupMoreDropdown() {
  const moreBtn = document.getElementById('more-tb-btn');
  const dropdown = document.getElementById('more-tb-dropdown');
  const content = document.getElementById('more-tb-content');
  if (!moreBtn || !dropdown) return;
  dropdown.style.display = 'none';

  function populateDropdown() {
    content.innerHTML = '';
    const sourceToolbar = mode === 'html' ? document.getElementById('html-toolbar') : document.getElementById('md-toolbar');
    if (!sourceToolbar) return;
    // Clone buttons except mode switchers and more button
    const btns = sourceToolbar.querySelectorAll('.tb:not(.mode-switch):not(#more-tb-btn)');
    btns.forEach(btn => {
      const clone = btn.cloneNode(true);
      // ensure click works
      clone.addEventListener('click', (e) => {
        e.preventDefault();
        btn.click();
        dropdown.style.display = 'none';
      });
      content.appendChild(clone);
    });
  }

  window.toggleMoreDropdown = function() {
    populateDropdown();
    const isVisible = dropdown.style.display === 'flex';
    dropdown.style.display = isVisible ? 'none' : 'flex';
  };

  moreBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    window.toggleMoreDropdown();
  });

  document.addEventListener('click', (e) => {
    if (!moreBtn.contains(e.target) && !dropdown.contains(e.target)) {
      dropdown.style.display = 'none';
    }
  });
}

// ── Image upload (button & drag‑and‑drop) ────────────────────────────────
function setupImageUpload() {
  const fileInput = document.getElementById('editor-image-upload');
  const uploadHtmlBtn = document.getElementById('upload-img-html');
  const uploadMdBtn = document.getElementById('upload-img-md');

  function triggerFileInput() {
    if (fileInput) fileInput.click();
  }

  if (uploadHtmlBtn) uploadHtmlBtn.addEventListener('click', triggerFileInput);
  if (uploadMdBtn) uploadMdBtn.addEventListener('click', triggerFileInput);

  async function uploadImage(file) {
    const fd = new FormData();
    fd.append('upload', file);
    fd.append('csrf', KUTBLOG_EDITOR.csrf);
    try {
      const res = await fetch('/admin/upload_media.php', {
        method: 'POST',
        body: fd
      });
      const data = await res.json();
      return data.url || null;
    } catch (e) {
      console.error('Upload error:', e);
      return null;
    }
  }

  async function insertImageUrl(url, alt = '') {
    const editor = document.getElementById('editor');
    editor.focus();
    document.execCommand('insertHTML', false, `<img src="${url}" alt="${alt}" style="max-width:100%;">`);
  }

  fileInput.addEventListener('change', async (e) => {
    const files = Array.from(e.target.files);
    for (const file of files) {
      const url = await uploadImage(file);
      if (url) {
        await insertImageUrl(url, file.name.replace(/\.[^/.]+$/, ''));
      }
    }
    fileInput.value = '';
  });

  // Drag & drop
  const dropZones = [document.getElementById('editor')];
  dropZones.forEach(zone => {
    if (!zone) return;
    zone.addEventListener('dragover', (e) => {
      e.preventDefault();
      e.dataTransfer.dropEffect = 'copy';
    });
    zone.addEventListener('drop', async (e) => {
      e.preventDefault();
      const files = Array.from(e.dataTransfer.files).filter(f => f.type.startsWith('image/'));
      for (const file of files) {
        const url = await uploadImage(file);
        if (url) {
          await insertImageUrl(url, file.name.replace(/\.[^/.]+$/, ''));
        }
      }
    });
  });
}

// ── Mobile Dropdown Menu ──────────────────────────────────────────────────
function setupMobileDropdown() {
  const htmlDropdownBtn = document.getElementById('mobile-dropdown-btn');
  const htmlDropdownMenu = document.getElementById('mobile-dropdown-menu');
  const htmlDropdownContent = document.getElementById('mobile-dropdown-content');
  
  const mdDropdownBtn = document.getElementById('mobile-dropdown-btn-md');
  const mdDropdownMenu = document.getElementById('mobile-dropdown-menu-md');
  const mdDropdownContent = document.getElementById('mobile-dropdown-content-md');
  
  function setupDropdown(dropdownBtn, dropdownMenu, dropdownContent, isMarkdown = false) {
    if (!dropdownBtn || !dropdownMenu) return;
    
    dropdownMenu.style.display = 'none';
    
    function populateDropdown() {
      dropdownContent.innerHTML = '';
      const sourceSelector = isMarkdown ? '.mobile-hidden-tools' : '.mobile-hidden-tools';
      const sourceToolbar = dropdownBtn.closest(isMarkdown ? '#md-toolbar' : '#html-toolbar');
      if (!sourceToolbar) return;
      
      const hiddenTools = sourceToolbar.querySelector(sourceSelector);
      if (!hiddenTools) return;
      
      // Clone all buttons from the hidden tools section
      const btns = hiddenTools.querySelectorAll('.tb');
      btns.forEach(btn => {
        const clone = btn.cloneNode(true);
        // Remove any existing event listeners and add new ones
        const newClone = clone.cloneNode(true);
        newClone.addEventListener('click', (e) => {
          e.preventDefault();
          e.stopPropagation();
          btn.click();
          dropdownMenu.style.display = 'none';
        });
        dropdownContent.appendChild(newClone);
      });
      
      // Also clone separators if any
      const separators = hiddenTools.querySelectorAll('.toolbar-sep');
      separators.forEach(sep => {
        const clone = sep.cloneNode(true);
        clone.style.margin = '4px 2px';
        dropdownContent.appendChild(clone);
      });
    }
    
    dropdownBtn.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      
      // Check if we're on mobile (≤480px)
      if (window.innerWidth > 480) {
        return; // Don't show dropdown on desktop/tablet
      }
      
      populateDropdown();
      
      // Position the dropdown - fixed positioning for Safari compatibility
      const rect = dropdownBtn.getBoundingClientRect();
      dropdownMenu.style.position = 'fixed';
      dropdownMenu.style.top = (rect.bottom + window.scrollY) + 'px';
      dropdownMenu.style.left = Math.max(10, rect.left) + 'px';
      dropdownMenu.style.right = 'auto';
      dropdownMenu.style.maxWidth = (window.innerWidth - 20) + 'px';
      
      const isVisible = dropdownMenu.style.display === 'flex';
      dropdownMenu.style.display = isVisible ? 'none' : 'flex';
      
      // Force reflow for Safari
      dropdownMenu.offsetHeight;
    });
    
    // Close dropdown when clicking outside
    document.addEventListener('click', (e) => {
      if (!dropdownBtn.contains(e.target) && !dropdownMenu.contains(e.target)) {
        dropdownMenu.style.display = 'none';
      }
    });
    
    // Close on escape key
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && dropdownMenu.style.display === 'flex') {
        dropdownMenu.style.display = 'none';
      }
    });
    
    // Close dropdown on window resize
    window.addEventListener('resize', () => {
      if (window.innerWidth > 480) {
        dropdownMenu.style.display = 'none';
      }
    });
  }
  
  // Setup HTML toolbar dropdown
  setupDropdown(htmlDropdownBtn, htmlDropdownMenu, htmlDropdownContent, false);
  
  // Setup Markdown toolbar dropdown
  setupDropdown(mdDropdownBtn, mdDropdownMenu, mdDropdownContent, true);
}

// ── Mobile toolbar helpers ────────────────────────────────────────────────
window.execMobile = function(cmd, val) {
  if (mode !== 'visual') return;
  exec(cmd, val);
};
window.execMobileLink = function() {
  if (mode !== 'html') return;
  insertLink();
};
window.execMobileImg = function() {
  if (mode !== 'html') return;
  insertImage();
};
window.execMobileAudio = function() {
  if (mode !== 'html') return;
  insertAudio();
};
window.execMobileVideo = function() {
  if (mode !== 'html') return;
  insertVideo();
};

// Mobile menu toggle for toolbar overflow
function setupMobileMenu() {
  const moreBtn = document.getElementById('tb-more-btn');
  const overflowMenu = document.getElementById('tb-overflow-menu');
  
  if (!moreBtn || !overflowMenu) return;
  
  // Initially hide the menu
  overflowMenu.style.display = 'none';
  
  moreBtn.addEventListener('click', function(e) {
    e.stopPropagation();
    e.preventDefault();
    
    if (overflowMenu.style.display === 'flex') {
      overflowMenu.style.display = 'none';
    } else {
      overflowMenu.style.display = 'flex';
      // Position the menu
      const rect = moreBtn.getBoundingClientRect();
      overflowMenu.style.position = 'fixed';
      overflowMenu.style.top = rect.bottom + 'px';
      overflowMenu.style.right = (window.innerWidth - rect.right) + 'px';
      
      // Close on click outside
      setTimeout(() => {
        const clickOutside = (event) => {
          if (!moreBtn.contains(event.target) && !overflowMenu.contains(event.target)) {
            overflowMenu.style.display = 'none';
            document.removeEventListener('click', clickOutside);
          }
        };
        document.addEventListener('click', clickOutside);
      }, 10);
    }
  });
  
  // Close on escape
  document.addEventListener('keydown', function(e) {
    if (e.key === 'Escape' && overflowMenu.style.display === 'flex') {
      overflowMenu.style.display = 'none';
    }
  });
}

// Initialize mobile menu
document.addEventListener('DOMContentLoaded', function() {
  setupMobileDropdown();
  setupMobileMenu();
  setupMoreDropdown();
  setupImageUpload();
  
  // Hide mobile dropdown on resize to desktop
  window.addEventListener('resize', function() {
    if (window.innerWidth > 480) {
      const dropdowns = document.querySelectorAll('.mobile-dropdown-menu');
      dropdowns.forEach(dropdown => {
        dropdown.style.display = 'none';
      });
    }
  });
});

// ── Focus mode ────────────────────────────────────────────────────────────
window.toggleFocus = function() {
  document.body.classList.toggle('focus-mode');
  const active = document.body.classList.contains('focus-mode');
  const focusBtn = document.getElementById('focus-btn');
  if (focusBtn) {
    focusBtn.setAttribute('title', active ? 'Salir del modo sin distracciones (Esc)' : 'Modo sin distracciones (F11)');
  }
};

const focusBtn = document.getElementById('focus-btn');
if (focusBtn) {
  focusBtn.addEventListener('click', toggleFocus);
}
document.addEventListener('keydown', e => {
  if (e.key === 'Escape' && document.body.classList.contains('focus-mode')) toggleFocus();
  if (e.key === 'F11' && !e.altKey) { e.preventDefault(); toggleFocus(); }
});

// Añadir al final del script existente, después de la función adjustMobileLayout()
function fixSidebarLayout() {
  if (window.innerWidth <= 1024) {
    const sidebar = document.querySelector('.editor-sidebar');
    const panels = sidebar?.querySelectorAll('.panel');
    
    if (panels) {
      panels.forEach(panel => {
        // Asegurar que cada panel tenga suficiente espacio
        panel.style.maxHeight = 'none';
        panel.style.overflow = 'visible';
        
        // Arreglar cualquier input dentro del panel
        const inputs = panel.querySelectorAll('input, textarea, select');
        inputs.forEach(input => {
          input.style.maxWidth = '100%';
          input.style.boxSizing = 'border-box';
        });
      });
    }
  }
}

// Ejecutar cuando se cargue y cuando cambie el tamaño
window.addEventListener('load', fixSidebarLayout);
window.addEventListener('resize', fixSidebarLayout);

// También ejecutar cuando se modifiquen los tags o categorías
const observer = new MutationObserver(function(mutations) {
  mutations.forEach(function(mutation) {
    if (mutation.type === 'childList' || mutation.type === 'characterData') {
      setTimeout(fixSidebarLayout, 100);
    }
  });
});

// Observar cambios en el sidebar
const sidebar = document.querySelector('.editor-sidebar');
if (sidebar) {
  observer.observe(sidebar, { 
    childList: true, 
    subtree: true,
    characterData: true 
  });
}

// fixIOSLayout removed – default layout works on iOS now.

// ── Backup Preview ────────────────────────────────────────────────────────
function previewBackup(timestamp, type, slug) {
    if (!confirm('Preview this backup version? You can copy content from the preview.')) {
        return;
    }
    
    fetch(`/admin/backup_preview.php?type=${encodeURIComponent(type)}&slug=${encodeURIComponent(slug)}&timestamp=${encodeURIComponent(timestamp)}&csrf=${KUTBLOG_EDITOR.csrf}`)
        .then(response => response.json())
        .then(data => {
            if (data.success && data.content) {
                // Open preview in a new window
                const previewWindow = window.open('', '_blank');
                const html = `
                    <!DOCTYPE html>
                    <html>
                    <head>
                        <title>Backup Preview - ${timestamp}</title>
                        <style>
                            body { font-family: sans-serif; padding: 2rem; max-width: 800px; margin: 0 auto; }
                            .header { background: #f0f0f0; padding: 1rem; border-radius: 4px; margin-bottom: 2rem; }
                            .content { line-height: 1.6; }
                            .actions { margin-top: 2rem; padding: 1rem; background: #f9f9f9; border-radius: 4px; }
                            button { padding: 0.5rem 1rem; margin-right: 0.5rem; cursor: pointer; }
                        </style>
                    </head>
                    <body>
                        <div class="header">
                            <h2>Backup Preview</h2>
                            <p><strong>Timestamp:</strong> ${timestamp}</p>
                            <p><strong>Article:</strong> ${slug}</p>
                        </div>
                        <div class="content">${data.content}</div>
                        <div class="actions">
                            <button onclick="window.close()">Close</button>
                            <button onclick="copyToClipboard('${data.content.replace(/'/g, "\\'")}')">Copy Content</button>
                        </div>
                        <script>
                            function copyToClipboard(text) {
                                navigator.clipboard.writeText(text).then(() => {
                                    alert('Content copied to clipboard!');
                                });
                            }
                        <\/script>
                    </body>
                    </html>
                `;
                previewWindow.document.write(html);
                previewWindow.document.close();
            } else {
                alert('Error loading backup: ' + (data.error || 'Unknown error'));
            }
        })
        .catch(error => {
            console.error('Error:', error);
            alert('Error loading backup');
        });
}

function deleteBackup(timestamp, type, slug) {
    if (!confirm('¿Eliminar esta copia de seguridad?')) return;
    fetch(`/admin/backup_preview.php?action=delete&type=${encodeURIComponent(type)}&slug=${encodeURIComponent(slug)}&timestamp=${encodeURIComponent(timestamp)}&csrf=${KUTBLOG_EDITOR.csrf}`)
        .then(r => r.json())
        .then(data => {
            if (data.success) {
                const el = document.getElementById('backup-item-' + timestamp);
                if (el) el.remove();
                const list = document.getElementById('backup-list-container');
                if (list && list.children.length === 0) {
                    const panel = document.getElementById('panel-version-history');
                    if (panel) panel.remove();
                }
            } else {
                alert('Error: ' + (data.error || 'No se pudo eliminar el backup'));
            }
        })
        .catch(() => alert('Error al eliminar la copia de seguridad.'));
}

function clearAllBackups(type, slug) {
    if (!confirm('¿Eliminar todo el historial de copias de seguridad de este artículo?')) return;
    fetch(`/admin/backup_preview.php?action=clear_all&type=${encodeURIComponent(type)}&slug=${encodeURIComponent(slug)}&csrf=${KUTBLOG_EDITOR.csrf}`)
        .then(r => r.json())
        .then(data => {
            if (data.success) {
                const panel = document.getElementById('panel-version-history');
                if (panel) panel.remove();
            } else {
                alert('Error: ' + (data.error || 'No se pudo limpiar el historial'));
            }
        })
        .catch(() => alert('Error al limpiar las copias de seguridad.'));
}

// ═══════════════════════════════════════════════════════════════════════════
// MODAL INSERTAR IMAGEN (URL / Cargar Ordenador / Biblioteca)
// ═══════════════════════════════════════════════════════════════════════════
window._imgModalCallback = null;
window._imgSelectedFile = null;
window._imgSelectedLibUrl = null;
window._imgLibFiles = [];
window._imgLibLoaded = false;

function openImageInsertModal(callback) {
  window._imgModalCallback = callback || null;
  resetUploadTab();
  const urlInput = document.getElementById('img-url-input');
  const urlAlt = document.getElementById('img-url-alt');
  const libAlt = document.getElementById('img-lib-alt');
  if (urlInput) urlInput.value = '';
  if (urlAlt) urlAlt.value = '';
  if (libAlt) libAlt.value = '';
  const urlPreview = document.getElementById('img-url-preview-wrap');
  if (urlPreview) urlPreview.style.display = 'none';

  switchImageModalTab('upload');
  const modal = document.getElementById('image-insert-modal');
  if (modal) modal.style.display = 'flex';
  loadMediaLibrary(false);
}

function closeImageInsertModal() {
  const modal = document.getElementById('image-insert-modal');
  if (modal) {
    modal.style.display = 'none';
    modal.style.zIndex = '';
  }
  window._imgModalCallback = null;
}

function switchImageModalTab(tab) {
  const tabs = ['upload', 'library', 'url'];
  tabs.forEach(t => {
    const btn = document.getElementById('tab-btn-' + t);
    const panel = document.getElementById('img-panel-' + t);
    if (btn) btn.classList.toggle('active', t === tab);
    if (panel) panel.style.display = (t === tab) ? 'flex' : 'none';
  });
  if (tab === 'library') {
    loadMediaLibrary(false);
  }
}

function handleImageFileSelected(file) {
  if (!file || !file.type.startsWith('image/')) {
    alert('Por favor, selecciona un archivo de imagen válido.');
    return;
  }
  window._imgSelectedFile = file;
  const preview = document.getElementById('img-upload-preview');
  const filename = document.getElementById('img-upload-filename');
  const filesize = document.getElementById('img-upload-filesize');
  const selectedWrap = document.getElementById('img-upload-selected');
  const dropzone = document.getElementById('img-dropzone');
  const submitBtn = document.getElementById('img-upload-submit-btn');
  const altInput = document.getElementById('img-upload-alt');

  if (preview) preview.src = URL.createObjectURL(file);
  if (filename) filename.textContent = file.name;
  if (filesize) filesize.textContent = (file.size / 1024).toFixed(1) + ' KB';
  if (selectedWrap) selectedWrap.style.display = 'flex';
  if (dropzone) dropzone.style.display = 'none';

  if (altInput && !altInput.value) {
    altInput.value = file.name.replace(/\.[^/.]+$/, '').replace(/[-_]/g, ' ');
  }

  if (submitBtn) submitBtn.disabled = false;
  const statusEl = document.getElementById('img-upload-status');
  if (statusEl) statusEl.style.display = 'none';
}

function resetUploadTab() {
  window._imgSelectedFile = null;
  const fileInput = document.getElementById('img-file-input');
  const preview = document.getElementById('img-upload-preview');
  const selectedWrap = document.getElementById('img-upload-selected');
  const dropzone = document.getElementById('img-dropzone');
  const submitBtn = document.getElementById('img-upload-submit-btn');
  const statusEl = document.getElementById('img-upload-status');
  const altInput = document.getElementById('img-upload-alt');

  if (fileInput) fileInput.value = '';
  if (preview) preview.src = '';
  if (selectedWrap) selectedWrap.style.display = 'none';
  if (dropzone) dropzone.style.display = 'block';
  if (submitBtn) submitBtn.disabled = true;
  if (statusEl) statusEl.style.display = 'none';
  if (altInput) altInput.value = '';
}

async function submitUploadTab() {
  if (!window._imgSelectedFile) return;
  const statusEl = document.getElementById('img-upload-status');
  const submitBtn = document.getElementById('img-upload-submit-btn');
  const altInput = document.getElementById('img-upload-alt');

  if (statusEl) {
    statusEl.className = 'img-status-msg info';
    statusEl.textContent = 'Subiendo imagen al servidor...';
    statusEl.style.display = 'block';
  }
  if (submitBtn) submitBtn.disabled = true;

  const fd = new FormData();
  fd.append('upload', window._imgSelectedFile);
  fd.append('csrf', KUTBLOG_EDITOR.csrf);

  try {
    const res = await fetch('/admin/upload_media.php', {
      method: 'POST',
      body: fd
    });
    const data = await res.json();
    if (data.error) {
      if (statusEl) {
        statusEl.className = 'img-status-msg error';
        statusEl.textContent = data.error;
      }
      if (submitBtn) submitBtn.disabled = false;
      return;
    }
    if (data.url) {
      if (statusEl) {
        statusEl.className = 'img-status-msg info';
        statusEl.textContent = '✓ Imagen subida con éxito';
      }
      const altText = (altInput && altInput.value.trim()) || window._imgSelectedFile.name.replace(/\.[^/.]+$/, '');
      finishImageInsert(data.url, altText);
      window._imgLibLoaded = false;
    }
  } catch (err) {
    if (statusEl) {
      statusEl.className = 'img-status-msg error';
      statusEl.textContent = 'Error al subir la imagen: ' + err.message;
    }
    if (submitBtn) submitBtn.disabled = false;
  }
}

async function loadMediaLibrary(force = false) {
  const grid = document.getElementById('img-lib-grid');
  if (!grid) return;
  if (window._imgLibLoaded && !force) {
    renderMediaLibraryGrid(window._imgLibFiles);
    return;
  }
  grid.innerHTML = '<div class="img-lib-empty">Cargando biblioteca de medios...</div>';
  try {
    const res = await fetch('/admin/media.php?json=1&type=image');
    const data = await res.json();
    if (data && data.ok && Array.isArray(data.files)) {
      window._imgLibFiles = data.files;
      window._imgLibLoaded = true;
      renderMediaLibraryGrid(window._imgLibFiles);
    } else {
      grid.innerHTML = '<div class="img-lib-empty">No se pudieron cargar las imágenes.</div>';
    }
  } catch (err) {
    grid.innerHTML = '<div class="img-lib-empty">Error al cargar la biblioteca: ' + err.message + '</div>';
  }
}

function renderMediaLibraryGrid(files) {
  const grid = document.getElementById('img-lib-grid');
  const submitBtn = document.getElementById('img-lib-submit-btn');
  if (!grid) return;
  grid.innerHTML = '';
  window._imgSelectedLibUrl = null;
  if (submitBtn) submitBtn.disabled = true;

  if (!files || files.length === 0) {
    grid.innerHTML = '<div class="img-lib-empty"><svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" style="margin-bottom:8px;opacity:0.6"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><polyline points="21 15 16 10 5 21"/></svg>No hay imágenes en la biblioteca.<br>Puedes subir una desde la pestaña "Cargar del ordenador".</div>';
    return;
  }

  files.forEach(file => {
    const item = document.createElement('div');
    item.className = 'img-lib-item';
    item.title = file.name;

    const img = document.createElement('img');
    img.src = file.url;
    img.alt = (file.meta && file.meta.alt) ? file.meta.alt : file.name;
    img.loading = 'lazy';

    const label = document.createElement('div');
    label.className = 'img-lib-item-name';
    label.textContent = file.name;

    item.appendChild(img);
    item.appendChild(label);

    item.addEventListener('click', () => {
      document.querySelectorAll('.img-lib-item.selected').forEach(el => el.classList.remove('selected'));
      item.classList.add('selected');
      window._imgSelectedLibUrl = file.url;
      const altInput = document.getElementById('img-lib-alt');
      const metaAlt = (file.meta && file.meta.alt) ? file.meta.alt : file.name.replace(/\.[^/.]+$/, '').replace(/[-_]/g, ' ');
      if (altInput) altInput.value = metaAlt;
      if (submitBtn) submitBtn.disabled = false;
    });

    item.addEventListener('dblclick', () => {
      window._imgSelectedLibUrl = file.url;
      const altInput = document.getElementById('img-lib-alt');
      const metaAlt = (file.meta && file.meta.alt) ? file.meta.alt : file.name.replace(/\.[^/.]+$/, '').replace(/[-_]/g, ' ');
      finishImageInsert(window._imgSelectedLibUrl, (altInput && altInput.value.trim()) || metaAlt);
    });

    grid.appendChild(item);
  });
}

function filterMediaLibrary(query) {
  const q = (query || '').toLowerCase().trim();
  if (!q) {
    renderMediaLibraryGrid(window._imgLibFiles);
    return;
  }
  const filtered = window._imgLibFiles.filter(f => (f.name || '').toLowerCase().includes(q) || ((f.meta && f.meta.alt) || '').toLowerCase().includes(q));
  renderMediaLibraryGrid(filtered);
}

function submitLibraryTab() {
  if (!window._imgSelectedLibUrl) return;
  const altInput = document.getElementById('img-lib-alt');
  const alt = altInput ? altInput.value.trim() : '';
  finishImageInsert(window._imgSelectedLibUrl, alt);
}

function previewUrlImage(url) {
  const wrap = document.getElementById('img-url-preview-wrap');
  const img = document.getElementById('img-url-preview-el');
  const clean = (url || '').trim();
  if (clean.startsWith('http://') || clean.startsWith('https://') || clean.startsWith('/')) {
    if (img) img.src = clean;
  } else {
    if (wrap) wrap.style.display = 'none';
  }
}

function submitUrlTab() {
  const urlInput = document.getElementById('img-url-input');
  const altInput = document.getElementById('img-url-alt');
  const url = (urlInput && urlInput.value.trim()) || '';
  if (!url) {
    if (urlInput) urlInput.focus();
    return;
  }
  const alt = (altInput && altInput.value.trim()) || '';
  finishImageInsert(url, alt);
}

function finishImageInsert(url, alt) {
  if (window._imgModalCallback && typeof window._imgModalCallback === 'function') {
    window._imgModalCallback(url, alt);
  } else {
    const curMode = window.currentEditorMode || mode;
    if (curMode === 'markdown') {
      const mdEd = document.getElementById('markdown-editor');
      if (mdEd) {
        const mdImg = `![${alt || ''}](${url})\n`;
        const start = mdEd.selectionStart || 0;
        const end = mdEd.selectionEnd || 0;
        mdEd.value = mdEd.value.substring(0, start) + mdImg + mdEd.value.substring(end);
        mdEd.selectionStart = mdEd.selectionEnd = start + mdImg.length;
        mdEd.focus();
        mdEd.dispatchEvent(new Event('input', { bubbles: true }));
      }
    } else if (curMode === 'raw') {
      const rawEd = document.getElementById('raw-editor');
      if (rawEd) {
        const htmlImg = `<img src="${url}" alt="${alt || ''}" class="prose-image align-center">\n`;
        const start = rawEd.selectionStart || 0;
        const end = rawEd.selectionEnd || 0;
        rawEd.value = rawEd.value.substring(0, start) + htmlImg + rawEd.value.substring(end);
        rawEd.selectionStart = rawEd.selectionEnd = start + htmlImg.length;
        rawEd.focus();
        rawEd.dispatchEvent(new Event('input', { bubbles: true }));
      }
    } else if (window.pmEditor) {
      window.pmEditor.chain().focus().setImage({ src: url, alt: alt || '' }).run();
    } else {
      const editor = document.getElementById('editor');
      if (editor) {
        editor.focus();
        document.execCommand('insertHTML', false, `<img src="${url}" alt="${alt || ''}" style="max-width:100%;">`);
      }
    }
  }
  closeImageInsertModal();
}

function openFeaturedImagePicker() {
  openImageInsertModal(function(url) {
    const featInput = document.getElementById('featured_image_input');
    if (featInput) {
      featInput.value = url;
      updateFeaturedPreviewState(url);
    }
  });
}

document.addEventListener('DOMContentLoaded', function() {
  const dropzone = document.getElementById('img-dropzone');
  const fileInput = document.getElementById('img-file-input');

  if (dropzone && fileInput) {
    dropzone.addEventListener('dragover', (e) => {
      e.preventDefault();
      dropzone.classList.add('dragover');
    });
    dropzone.addEventListener('dragleave', () => {
      dropzone.classList.remove('dragover');
    });
    dropzone.addEventListener('drop', (e) => {
      e.preventDefault();
      dropzone.classList.remove('dragover');
      if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
        handleImageFileSelected(e.dataTransfer.files[0]);
      }
    });
    fileInput.addEventListener('change', (e) => {
      if (e.target.files && e.target.files.length > 0) {
        handleImageFileSelected(e.target.files[0]);
      }
    });
  }

  document.addEventListener('keydown', function(e) {
    if (e.key === 'Escape') {
      const modal = document.getElementById('image-insert-modal');
      if (modal && modal.style.display !== 'none') {
        closeImageInsertModal();
      }
      const gModal = document.getElementById('gallery-builder-modal');
      if (gModal && gModal.style.display !== 'none') {
        closeGalleryBuilderModal();
      }
    }
  });
});

// Keyboard resize listener removed – no longer needed.

// No longer needed – default touch behavior is now allowed.


// ── Gallery Builder Logic ────────────────────────────────────────────────
let _galleryCurrentItems = [];
let _galleryCurrentLayout = 'grid';
let _galleryCurrentColumns = 3;
let _gallerySaveCallback = null;

function openGalleryBuilderModal(currentData = null, onSaveCallback = null) {
  _gallerySaveCallback = onSaveCallback || null;
  const modal = document.getElementById('gallery-builder-modal');
  const submitBtn = document.getElementById('gallery-submit-btn');

  if (currentData) {
    _galleryCurrentLayout = currentData.layout || 'grid';
    _galleryCurrentColumns = currentData.columns || 3;
    _galleryCurrentItems = Array.isArray(currentData.images) ? JSON.parse(JSON.stringify(currentData.images)) : [];
    if (submitBtn) submitBtn.textContent = 'Actualizar galería';
  } else {
    _galleryCurrentLayout = 'grid';
    _galleryCurrentColumns = 3;
    _galleryCurrentItems = [];
    if (submitBtn) submitBtn.textContent = 'Insertar galería';
  }

  setGalleryLayout(_galleryCurrentLayout);
  const colSelect = document.getElementById('gallery-columns-select');
  if (colSelect) colSelect.value = String(_galleryCurrentColumns);

  renderGalleryBuilderItems();

  if (modal) modal.style.display = 'flex';
}

function closeGalleryBuilderModal() {
  const modal = document.getElementById('gallery-builder-modal');
  if (modal) modal.style.display = 'none';
  _gallerySaveCallback = null;
  _galleryCurrentItems = [];
}

function setGalleryLayout(layout) {
  _galleryCurrentLayout = layout;
  const gridBtn = document.getElementById('gallery-layout-grid-btn');
  const carouselBtn = document.getElementById('gallery-layout-carousel-btn');
  const colsWrap = document.getElementById('gallery-columns-wrap');

  if (gridBtn && carouselBtn) {
    if (layout === 'grid') {
      gridBtn.classList.add('active');
      gridBtn.style.background = 'var(--accent, #6366f1)';
      gridBtn.style.color = '#fff';
      carouselBtn.classList.remove('active');
      carouselBtn.style.background = 'transparent';
      carouselBtn.style.color = 'var(--text)';
      if (colsWrap) colsWrap.style.display = 'flex';
    } else {
      carouselBtn.classList.add('active');
      carouselBtn.style.background = 'var(--accent, #6366f1)';
      carouselBtn.style.color = '#fff';
      gridBtn.classList.remove('active');
      gridBtn.style.background = 'transparent';
      gridBtn.style.color = 'var(--text)';
      if (colsWrap) colsWrap.style.display = 'none';
    }
  }
}

async function handleGalleryFilesSelected(files) {
  if (!files || files.length === 0) return;
  const fileList = Array.from(files).filter(f => f.type.startsWith('image/'));
  if (fileList.length === 0) {
    alert('Por favor selecciona archivos de imagen válidos.');
    return;
  }

  const progressWrap = document.getElementById('gallery-upload-progress');
  const progressText = document.getElementById('gallery-upload-progress-text');
  if (progressWrap) progressWrap.style.display = 'block';

  let doneCount = 0;
  for (let i = 0; i < fileList.length; i++) {
    const file = fileList[i];
    if (progressText) progressText.textContent = `${doneCount}/${fileList.length}`;

    const fd = new FormData();
    fd.append('upload', file);
    fd.append('csrf', KUTBLOG_EDITOR.csrf);

    try {
      const res = await fetch('/admin/upload_media.php', {
        method: 'POST',
        body: fd
      });
      const data = await res.json();
      if (data && data.url) {
        _galleryCurrentItems.push({
          url: data.url,
          alt: file.name.replace(/\.[^/.]+$/, '').replace(/[-_]/g, ' '),
          caption: ''
        });
        renderGalleryBuilderItems();
      }
    } catch (err) {
      console.error('Error uploading gallery image:', err);
    }
    doneCount++;
    if (progressText) progressText.textContent = `${doneCount}/${fileList.length}`;
  }

  if (progressWrap) {
    setTimeout(() => { progressWrap.style.display = 'none'; }, 800);
  }
  const fileInput = document.getElementById('gallery-multi-upload-input');
  if (fileInput) fileInput.value = '';
}

function renderGalleryBuilderItems() {
  const container = document.getElementById('gallery-items-container');
  const countEl = document.getElementById('gallery-items-count');
  if (countEl) countEl.textContent = `${_galleryCurrentItems.length} foto${_galleryCurrentItems.length === 1 ? '' : 's'}`;
  if (!container) return;

  if (_galleryCurrentItems.length === 0) {
    container.innerHTML = `
      <div style="grid-column: 1 / -1; display:flex; flex-direction:column; align-items:center; justify-content:center; padding:35px 20px; color:var(--muted); text-align:center;">
        <svg width="36" height="36" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" style="margin-bottom:8px; opacity:0.6;"><rect x="3" y="3" width="7" height="7"></rect><rect x="14" y="3" width="7" height="7"></rect><rect x="14" y="14" width="7" height="7"></rect><rect x="3" y="14" width="7" height="7"></rect></svg>
        <div style="font-size:0.9rem; font-weight:600; margin-bottom:4px;">No hay fotos en esta galería aún</div>
        <div style="font-size:0.8rem;">Pulsa "Subir fotos del ordenador" (puedes seleccionar varias a la vez), "Elegir de la biblioteca" o "Añadir por URL".</div>
      </div>
    `;
    return;
  }

  container.innerHTML = '';
  _galleryCurrentItems.forEach((item, idx) => {
    const card = document.createElement('div');
    card.className = 'gallery-builder-card';
    card.style.cssText = 'position:relative; background:var(--surface2); border:1px solid var(--border); border-radius:10px; overflow:hidden; display:flex; flex-direction:column; box-shadow:0 2px 8px rgba(0,0,0,0.06);';

    const thumbWrap = document.createElement('div');
    thumbWrap.style.cssText = 'position:relative; width:100%; height:130px; background:#0b0c10; overflow:hidden;';

    const img = document.createElement('img');
    img.src = item.url;
    img.style.cssText = 'width:100%; height:100%; object-fit:cover; display:block;';
    thumbWrap.appendChild(img);

    // Delete button
    const delBtn = document.createElement('button');
    delBtn.type = 'button';
    delBtn.title = 'Eliminar foto de la galería';
    delBtn.innerHTML = '&times;';
    delBtn.style.cssText = 'position:absolute; top:6px; right:6px; background:rgba(239,68,68,0.85); color:#fff; border:none; border-radius:50%; width:26px; height:26px; cursor:pointer; display:flex; align-items:center; justify-content:center; font-size:16px; line-height:1; transition:all 0.15s;';
    delBtn.onmouseover = () => { delBtn.style.background = '#ef4444'; delBtn.style.transform = 'scale(1.1)'; };
    delBtn.onmouseout = () => { delBtn.style.background = 'rgba(239,68,68,0.85)'; delBtn.style.transform = 'scale(1)'; };
    delBtn.onclick = (e) => {
      e.stopPropagation();
      removeGalleryItem(idx);
    };
    thumbWrap.appendChild(delBtn);

    // Reorder buttons (left / right)
    const reorderWrap = document.createElement('div');
    reorderWrap.style.cssText = 'position:absolute; bottom:6px; left:6px; display:flex; gap:4px;';

    if (idx > 0) {
      const leftBtn = document.createElement('button');
      leftBtn.type = 'button';
      leftBtn.title = 'Mover hacia la izquierda';
      leftBtn.innerHTML = '←';
      leftBtn.style.cssText = 'background:rgba(20,22,28,0.8); color:#fff; border:1px solid rgba(255,255,255,0.25); border-radius:4px; padding:2px 7px; font-size:11px; cursor:pointer;';
      leftBtn.onclick = (e) => { e.stopPropagation(); moveGalleryItem(idx, -1); };
      reorderWrap.appendChild(leftBtn);
    }
    if (idx < _galleryCurrentItems.length - 1) {
      const rightBtn = document.createElement('button');
      rightBtn.type = 'button';
      rightBtn.title = 'Mover hacia la derecha';
      rightBtn.innerHTML = '→';
      rightBtn.style.cssText = 'background:rgba(20,22,28,0.8); color:#fff; border:1px solid rgba(255,255,255,0.25); border-radius:4px; padding:2px 7px; font-size:11px; cursor:pointer;';
      rightBtn.onclick = (e) => { e.stopPropagation(); moveGalleryItem(idx, 1); };
      reorderWrap.appendChild(rightBtn);
    }
    thumbWrap.appendChild(reorderWrap);
    card.appendChild(thumbWrap);

    // Input fields
    const inputsWrap = document.createElement('div');
    inputsWrap.style.cssText = 'padding:8px 10px; display:flex; flex-direction:column; gap:6px;';

    const capInput = document.createElement('input');
    capInput.type = 'text';
    capInput.placeholder = 'Pie de foto (opcional)';
    capInput.value = item.caption || '';
    capInput.style.cssText = 'width:100%; font-size:0.8rem; padding:4px 8px; border:1px solid var(--border); border-radius:5px; background:var(--surface); color:var(--text);';
    capInput.oninput = (e) => { _galleryCurrentItems[idx].caption = e.target.value; };
    inputsWrap.appendChild(capInput);

    const altInput = document.createElement('input');
    altInput.type = 'text';
    altInput.placeholder = 'Texto alternativo (alt)';
    altInput.value = item.alt || '';
    altInput.style.cssText = 'width:100%; font-size:0.75rem; padding:3px 8px; border:1px solid var(--border); border-radius:5px; background:var(--surface); color:var(--muted);';
    altInput.oninput = (e) => { _galleryCurrentItems[idx].alt = e.target.value; };
    inputsWrap.appendChild(altInput);

    card.appendChild(inputsWrap);
    container.appendChild(card);
  });
}

function removeGalleryItem(idx) {
  _galleryCurrentItems.splice(idx, 1);
  renderGalleryBuilderItems();
}

function moveGalleryItem(idx, dir) {
  const target = idx + dir;
  if (target < 0 || target >= _galleryCurrentItems.length) return;
  const temp = _galleryCurrentItems[idx];
  _galleryCurrentItems[idx] = _galleryCurrentItems[target];
  _galleryCurrentItems[target] = temp;
  renderGalleryBuilderItems();
}

function addGalleryImageUrlPrompt() {
  const url = prompt('Introduce la URL directa de la imagen:');
  if (!url || !url.trim()) return;
  _galleryCurrentItems.push({
    url: url.trim(),
    alt: '',
    caption: ''
  });
  renderGalleryBuilderItems();
}

function openGalleryMediaPicker() {
  openImageInsertModal(function(url) {
    if (url) {
      _galleryCurrentItems.push({
        url: url,
        alt: '',
        caption: ''
      });
      renderGalleryBuilderItems();
    }
  });
  const modal = document.getElementById('image-insert-modal');
  if (modal) modal.style.zIndex = '100001';
  if (typeof switchImageModalTab === 'function') {
    switchImageModalTab('library');
  }
}

function submitGalleryBuilder() {
  if (_galleryCurrentItems.length === 0) {
    alert('Por favor añade al menos una imagen a la galería.');
    return;
  }

  const colSelect = document.getElementById('gallery-columns-select');
  _galleryCurrentColumns = colSelect ? parseInt(colSelect.value) || 3 : 3;

  const galleryData = {
    layout: _galleryCurrentLayout,
    columns: _galleryCurrentColumns,
    images: _galleryCurrentItems
  };

  if (_gallerySaveCallback) {
    _gallerySaveCallback(galleryData);
    closeGalleryBuilderModal();
    return;
  }

  // Inserción nueva
  const curMode = mode || 'visual';
  if (curMode === 'visual' && window.pmEditor) {
    window.pmEditor.chain().focus().setGallery(galleryData).run();
  } else {
    const isCarousel = galleryData.layout === 'carousel';
    let html = `\n<div class="kutblog-gallery layout-${galleryData.layout}" data-layout="${galleryData.layout}" data-columns="${galleryData.columns}" data-images="${encodeURIComponent(JSON.stringify(galleryData.images))}">\n`;
    if (isCarousel) {
      html += `  <div class="kutblog-gallery-carousel">\n    <div class="kutblog-carousel-track">\n`;
      galleryData.images.forEach(img => {
        html += `      <figure class="kutblog-gallery-item"><img src="${img.url}" alt="${img.alt || ''}" loading="lazy">${img.caption ? `<figcaption>${img.caption}</figcaption>` : ''}</figure>\n`;
      });
      html += `    </div>\n    <button type="button" class="kutblog-carousel-btn prev" aria-label="Anterior">‹</button>\n    <button type="button" class="kutblog-carousel-btn next" aria-label="Siguiente">›</button>\n  </div>\n</div>\n`;
    } else {
      html += `  <div class="kutblog-gallery-grid cols-${galleryData.columns}" style="--gallery-cols: ${galleryData.columns};">\n`;
      galleryData.images.forEach(img => {
        html += `    <figure class="kutblog-gallery-item"><img src="${img.url}" alt="${img.alt || ''}" loading="lazy">${img.caption ? `<figcaption>${img.caption}</figcaption>` : ''}</figure>\n`;
      });
      html += `  </div>\n</div>\n`;
    }

    if (curMode === 'markdown') {
      const mdEd = document.getElementById('markdown-editor');
      if (mdEd) {
        const start = mdEd.selectionStart || 0;
        const end = mdEd.selectionEnd || 0;
        mdEd.value = mdEd.value.substring(0, start) + html + mdEd.value.substring(end);
        mdEd.selectionStart = mdEd.selectionEnd = start + html.length;
        mdEd.focus();
        mdEd.dispatchEvent(new Event('input', { bubbles: true }));
      }
    } else {
      const rawEd = document.getElementById('raw-editor');
      if (rawEd) {
        const start = rawEd.selectionStart || 0;
        const end = rawEd.selectionEnd || 0;
        rawEd.value = rawEd.value.substring(0, start) + html + rawEd.value.substring(end);
        rawEd.selectionStart = rawEd.selectionEnd = start + html.length;
        rawEd.focus();
        rawEd.dispatchEvent(new Event('input', { bubbles: true }));
      }
    }
  }

  closeGalleryBuilderModal();
}

// Floating buttons logic for mobile & Ctrl+S shortcut
(function() {
    const floatingContainer = document.getElementById('floating-buttons-container');
    const floatingFocusBtn  = document.getElementById('floating-focus-btn');
    const floatingPreviewBtn= document.getElementById('floating-preview-btn');
    const floatingPublishBtn= document.getElementById('floating-publish-btn');
    const publishBtn        = document.getElementById('publish-btn');
    const form              = document.getElementById('editor-form');

    if (!floatingContainer || !floatingPublishBtn) return;

    floatingFocusBtn?.addEventListener('click', function() {
        if (typeof window.toggleFocus === 'function') {
            window.toggleFocus();
        }
    });

    floatingPreviewBtn?.addEventListener('click', function() {
        if (typeof window.openPreview === 'function') {
            window.openPreview();
        }
    });

    floatingPublishBtn?.addEventListener('click', function() {
        if (typeof syncContentBeforeSave === 'function') {
            syncContentBeforeSave();
        }
        form?.submit();
    });

    function checkMobile() {
        const isMobile = window.innerWidth <= 1024;
        if (isMobile) {
            if (publishBtn) publishBtn.style.display = 'none';
            floatingContainer.style.display = 'flex';
        } else {
            if (publishBtn) publishBtn.style.display = '';
            floatingContainer.style.display = 'none';
        }
    }

    window.addEventListener('resize', checkMobile);
    checkMobile();

    // Ctrl+S / Cmd+S save shortcut
    window.addEventListener('keydown', function(e) {
        if ((e.ctrlKey || e.metaKey) && (e.key === 's' || e.key === 'S')) {
            e.preventDefault();
            if (typeof syncContentBeforeSave === 'function') {
                syncContentBeforeSave();
            }
            form?.submit();
        }
    });
})();
