<?php
/** Estadísticas de contenido para KutBlog. Autor: Carlos M. */
defined('ROOT_PATH') || exit;
require_once __DIR__ . '/lib.php';
require_once __DIR__ . '/render.php';

cms_add_hook('theme_rendered_html', 'kb_stats_filter');
// El núcleo llama a clear_cache() después de guardar, borrar, enviar a la
// papelera y restaurar. Secciones también lo hace al mover entradas en bloque.
cms_add_hook('content_cache_cleared', 'kb_stats_invalidate');
