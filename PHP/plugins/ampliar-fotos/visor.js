(() => {
  function button(label, action) {
    const element = document.createElement('button');
    element.type = 'button';
    element.textContent = label;
    element.addEventListener('click', action);
    return element;
  }
  function attachViewer(photos) {
    if (!photos.length) return;
    let selected = 0;
    const dialog = document.createElement('dialog');
    dialog.className = 'ampliar-fotos-visor';
    dialog.setAttribute('aria-label', 'Galería de imágenes');
    const enlarged = document.createElement('img');
    const caption = document.createElement('p');
    caption.setAttribute('aria-live', 'polite');
    function show(index) {
      selected = (index + photos.length) % photos.length;
      const photo = photos[selected];
      enlarged.src = photo.currentSrc || photo.src;
      enlarged.alt = photo.alt;
      const text = photo.closest('figure')?.querySelector('figcaption')?.textContent || '';
      caption.textContent = [String(selected + 1) + ' / ' + photos.length, text].filter(Boolean).join(' · ');
    }
    const controls = document.createElement('div');
    if (photos.length > 1) controls.append(button('Anterior', () => show(selected - 1)), button('Siguiente', () => show(selected + 1)));
    controls.append(button('Cerrar', () => dialog.close()));
    dialog.append(enlarged, caption, controls);
    document.body.append(dialog);
    dialog.addEventListener('keydown', e => {
      if (e.key === 'ArrowLeft') show(selected - 1);
      if (e.key === 'ArrowRight') show(selected + 1);
    });
    photos.forEach((photo, i) => {
      function open() { show(i); dialog.showModal(); }
      photo.classList.add('kutblog-zoom-photo');
      photo.tabIndex = 0;
      photo.setAttribute('role', 'button');
      photo.setAttribute('aria-haspopup', 'dialog');
      photo.setAttribute('aria-label', 'Ampliar imagen ' + (i + 1) + (photo.alt ? ' · ' + photo.alt : ''));
      photo.addEventListener('click', open);
      photo.addEventListener('keydown', event => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault();
          open();
        }
      });
    });
  }
  for (const body of document.querySelectorAll('.prose, .calendar-prose')) {
    const article = body.closest('article');
    const hero = article?.querySelector('.article-hero img, img.article-featured, .featured-image img');
    const photos = [...(hero ? [hero] : []), ...body.querySelectorAll('img')];
    attachViewer(photos.filter(photo => !photo.closest(
      '.kutblog-gallery, .kutblog-zoom-photo, a, button, [role="button"], [aria-hidden="true"], .emoji, .emojione'
    )));
  }
})();
