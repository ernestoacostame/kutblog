<?php
/** php plugins/estadisticas/tests/run.php — fixtures aisladas, sin tocar el sitio. */
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
ob_start();
$source = dirname(__DIR__, 3);
$temporary = sys_get_temp_dir() . '/kb-stats-' . bin2hex(random_bytes(6));
define('ROOT_PATH', $temporary);
define('CONTENT_PATH', $temporary . '/content');
define('CACHE_PATH', $temporary . '/cache');
define('THEMES_PATH', $temporary . '/themes');
define('CMS_NAME', 'Pruebas');
foreach (['', '/content', '/content/articles', '/content/pages', '/cache', '/themes', '/themes/default'] as $dir) mkdir($temporary . $dir, 0700);
register_shutdown_function(static function () use ($temporary): void {
    // También las regeneraciones registradas posteriormente deben ver un entorno retirado.
    $files = new RecursiveIteratorIterator(new RecursiveDirectoryIterator($temporary, FilesystemIterator::SKIP_DOTS), RecursiveIteratorIterator::CHILD_FIRST);
    foreach ($files as $file) {
        if ($file->isDir() && !$file->isLink()) rmdir($file->getPathname()); else unlink($file->getPathname());
    }
    rmdir($temporary);
});
function cms_config(): array { return ['base_url' => 'https://example.org']; }
function cms_canonical_base_url(): string { return 'https://example.org'; }
function base_url(): string { return cms_canonical_base_url(); }
function cms_plugin_is_active(string $id): bool { return false; }
function cms_is_local_production_request(): bool { return false; }
function active_theme(): string { return 'default'; }
function site_logo(): string { return ''; }
function site_favicon(): string { return ''; }
function cms_favicon_tags(): string { return ''; }
require $source . '/core/hooks.php';
require $source . '/core/content.php';
require $source . '/core/theme.php';
require $source . '/plugins/secciones/lib.php';
cms_add_hook('content_saved', 'kb_sec_content_saved');
require $source . '/plugins/personalizacion/pages.php';
cms_add_hook('page_url', 'personalizacion_page_url');
require dirname(__DIR__) . '/estadisticas.php';
function fixture(string $name, array $data): void {
    unset($GLOBALS['__kb_stats_cache']);
    file_put_contents(CONTENT_PATH . '/' . $name . '.json', json_encode($data, JSON_UNESCAPED_UNICODE));
}
function post(string $slug, string $date = '2026-01-15T12:00:00+01:00', string $status = 'published'): array {
    return ['slug' => $slug, 'title' => $slug, 'created_at' => $date, 'status' => $status, 'content' => '<p>Hola mundo, árbol</p>'];
}
$checks = 0;
function check(bool $ok, string $label): void {
    global $checks;
    $checks++;
    if (!$ok) throw new RuntimeException($label);
    echo "OK $label\n";
}
fixture('secciones_config', ['default' => 'blog', 'sections' => ['blog' => [], 'notas' => [], 'otro' => []]]);
fixture('secciones', ['nota' => 'notas', 'extra' => 'otro', 'huérfano' => 'retirada']);
fixture('articles/articulo', post('articulo'));
fixture('articles/nota', post('nota', '2026-02-01T00:30:00+02:00'));
fixture('articles/antiguo', post('antiguo', '2024-12-31'));
fixture('articles/huérfano', post('huérfano', '2026-03-01'));
fixture('articles/extra', post('extra'));
fixture('articles/borrador', post('borrador', '2026-01-01', 'draft'));
fixture('articles/programado', post('programado', '2027-01-01', 'scheduled'));
fixture('articles/malafecha', post('malafecha', '2026-02-30'));
fixture('pages/ignorada', post('ignorada'));
file_put_contents(CONTENT_PATH . '/articles/roto.json', '{');
try {
    $data = kb_stats_get();
    check($data['totals']['total'] === 4 && $data['totals']['blog'] === 3 && $data['totals']['notas'] === 1, 'clasificación, secciones retiradas y exclusión de otras secciones, páginas y no publicados');
    check($data['active_years'] === 2 && $data['years'][2026]['months'][2]['notas'] === 1, 'años activos y fecha local de publicación');
    check(count($data['years'][2026]['months']) === 12 && $data['totals']['words'] === 12, 'doce meses y palabras Unicode');
    check(is_file(kb_stats_path()) && kb_stats_valid(kb_stats_read(kb_stats_path()), kb_stats_source()), 'caché persistida válida');
    touch(kb_stats_path(), 1234567890);
    kb_stats_get(); clearstatcache();
    check(filemtime(kb_stats_path()) === 1234567890, 'lectura caliente sin reescritura');
    $map = kb_stats_read(CONTENT_PATH . '/secciones.json'); $map['articulo'] = 'notas'; fixture('secciones', $map);
    check(kb_stats_get()['totals']['notas'] === 2, 'cambio de sección detectado sin esperar al siguiente segundo');
    $config = kb_stats_read(CONTENT_PATH . '/secciones_config.json'); $config['default'] = 'notas'; fixture('secciones_config', $config);
    check(kb_stats_get()['totals']['notas'] === 4, 'cambio de sección predeterminada invalida la firma');
    $config['default'] = 'blog'; fixture('secciones_config', $config);
    kb_sec_reset_cache();
    $saved = false;
    save_content('articles', post('nueva'), ['kb_section' => 'notas'], $saved);
    check($saved && !is_file(kb_stats_path()), 'guardado real invalida caché');
    check(kb_stats_get()['totals']['notas'] === 3, 'regeneración después de guardar el mapa de Secciones');
    $edited = post('nueva', '2025-06-01'); $edited['original_slug'] = 'nueva'; $edited['slug'] = 'renombrada';
    save_content('articles', $edited);
    $data = kb_stats_get();
    check($data['years'][2025]['months'][6]['notas'] === 1 && $data['totals']['total'] === 5, 'edición de fecha y slug conserva clasificación sin duplicar');
    save_content('articles', post('renombrada', '2025-06-01', 'draft'));
    check(kb_stats_get()['totals']['total'] === 4, 'retirar publicación');
    save_content('articles', post('renombrada', '2025-06-01'));
    check(trash_content('articles', 'renombrada') && kb_stats_get()['totals']['total'] === 4, 'papelera real');
    check(restore_content('articles', 'renombrada') && kb_stats_get()['totals']['total'] === 5, 'restauración real');
    check(delete_content('articles', 'renombrada') && kb_stats_get()['totals']['total'] === 4, 'borrado real');
    unset($GLOBALS['__kb_stats_cache']);
    file_put_contents(kb_stats_path(), '{roto');
    check(kb_stats_get()['totals']['total'] === 4, 'recuperación de JSON corrupto');
    // La regeneración de fin de petición debe persistir sin visitar un shortcode.
    $child = 'define("ROOT_PATH", ' . var_export(ROOT_PATH, true) . ');'
        . 'define("CONTENT_PATH", ' . var_export(CONTENT_PATH, true) . ');'
        . 'define("CACHE_PATH", ' . var_export(CACHE_PATH, true) . ');'
        . 'require ' . var_export($source . '/core/hooks.php', true) . ';'
        . 'require ' . var_export($source . '/core/content.php', true) . ';'
        . 'require ' . var_export(dirname(__DIR__) . '/estadisticas.php', true) . ';clear_cache();';
    exec(escapeshellarg(PHP_BINARY) . ' -r ' . escapeshellarg($child), $childOutput, $childStatus);
    check($childStatus === 0 && kb_stats_valid(kb_stats_read(kb_stats_path()), kb_stats_source()), 'regeneración automática al finalizar petición sin renderizar shortcodes');
    $raw = '[content-stats-totales /]' . "\n\n" . '[content-stats-grafico /]' . "\n\n" . '[content-stats-articulos year="2026" /]';
    foreach ([$raw, flux_markdown($raw)] as $html) {
        $output = cms_apply_filters('theme_rendered_html', $html);
        check(substr_count($output, 'class="kb-stats"') === 3 && substr_count($output, '<svg ') === 2 && !str_contains($output, '[content-stats-'), 'tres shortcodes HTML/Markdown');
        check(str_contains($output, '>Ene</text>') && str_contains($output, '>Dic</text>') && !str_contains($output, '<p><style>'), 'gráfico mensual completo y bloques fuera de párrafos');
        check(substr_count($output, '<table>') === 1 && substr_count($output, '<h2>') === 3, 'solo tabla resumen y un título por tarjeta');
    }
    $empty = kb_stats_render('articulos', '1999');
    check(str_contains($empty, '>Dic</text>') && substr_count($empty, '<rect ') === 24 && !str_contains($empty, 'class="ks-value"') && !str_contains($empty, '<table>'), 'año sin publicaciones: doce meses sin tablas ni etiquetas cero');
    check(!str_contains(kb_stats_render('grafico'), '<table>'), 'evolución anual sin tabla inferior');
    check(substr_count(kb_stats_render('totales'), '<tr>') === 5, 'tabla resumen con cinco métricas');
    $chart = kb_stats_chart(['Ene' => ['blog' => 5, 'notas' => 0], 'Feb' => ['blog' => 3, 'notas' => 2]], 'Prueba');
    check(substr_count($chart, 'class="ks-value"') === 3 && str_contains($chart, '>5</text>') && str_contains($chart, '>3</text>') && str_contains($chart, '>2</text>') && str_contains($chart, '<title>Ene · Blog: 5</title>'), 'valores positivos sobre barras y detalle en tooltip');
    foreach (['26', '20260', '２０２６', '2026" onload="x', '../2026', '<script>'] as $bad) {
        check(kb_stats_render('articulos', $bad) === '', 'rechazo de año inválido: ' . $bad);
    }
    $invalid = '[content-stats-articulos year="2026" extra="x" /]';
    check(kb_stats_filter($invalid) === $invalid, 'rechazo de atributos adicionales');
    $literal = '<pre><code>' . $raw . '</code></pre><a title="[content-stats-totales /]">ejemplo</a><!-- [content-stats-totales /] --><script>"[content-stats-totales /]"</script>';
    $literal .= '<a title="a > [content-stats-totales /]">enlace</a><a title="<p>[content-stats-totales /]</p>">enlace</a>';
    check(kb_stats_filter($literal) === $literal, 'ejemplos, atributos, comentarios y scripts preservados');
    check(kb_stats_escape('<img onerror="x">') === '&lt;img onerror=&quot;x&quot;&gt;', 'escape HTML');
    // Ajuste de visibilidad: por defecto visible; apagado retira solo lo válido.
    check(!is_file(kb_stats_settings_path()) && kb_stats_enabled(), 'sin ajuste guardado, visible por defecto');
    $cacheHash = hash_file('sha256', kb_stats_path());
    check(kb_stats_save_enabled(false) && !kb_stats_enabled(), 'guardar apagado');
    check(hash_file('sha256', kb_stats_path()) === $cacheHash && kb_stats_valid(kb_stats_read(kb_stats_path()), kb_stats_source()), 'apagar no invalida la caché calculada');
    $wrapped = '<p>Antes</p><p>[content-stats-totales /]</p><p>Después</p>';
    $off = cms_apply_filters('theme_rendered_html', $wrapped);
    check(substr_count($off, '<p>') === 2 && str_contains($off, '<p>Antes</p>') && str_contains($off, '<p>Después</p>')
        && !str_contains($off, 'content-stats') && !str_contains($off, 'kb-stats'), 'apagado: texto conservado, shortcode y párrafo vacío retirados');
    $offRaw = cms_apply_filters('theme_rendered_html', $raw);
    check(!str_contains($offRaw, '[content-stats-') && !str_contains($offRaw, '<svg ') && !str_contains($offRaw, 'kb-stats'), 'apagado: tres shortcodes sin renderizar ni visibles');
    $offLiteral = cms_apply_filters('theme_rendered_html', $literal);
    check(str_contains($offLiteral, '<pre><code>' . $raw . '</code></pre>') && str_contains($offLiteral, 'title="[content-stats-totales /]"')
        && str_contains($offLiteral, '<!-- [content-stats-totales /] -->'), 'apagado: ejemplos, atributos y comentarios intactos');
    check(str_contains($offLiteral, '<a title="a > [content-stats-totales /]">enlace</a>'), 'apagado: atributo con > conservado');
    check(kb_stats_save_enabled(true) && str_contains(cms_apply_filters('theme_rendered_html', $wrapped), 'class="kb-stats"'), 'reactivar vuelve a renderizar');
    check(json_decode((string) file_get_contents(kb_stats_settings_path()), true) === ['enabled' => true], 'ajuste guardado como JSON');
    file_put_contents(THEMES_PATH . '/default/single.php', '<?php echo ($post["content_format"] ?? "") === "markdown" ? flux_markdown($post["content"]) : $post["content"];');
    foreach (['articles', 'pages'] as $type) {
        ob_start(); render_theme('single', ['post' => ['content' => $raw, 'content_format' => 'markdown'], 'type' => $type]); $html = ob_get_clean();
        check(substr_count($html, 'class="kb-stats"') === 3, 'render_theme real: ' . $type);
    }
    // Ruta real de Personalización en un subproceso: finaliza con exit por contrato.
    if (($argv[1] ?? '') === '--route') {
        fixture('pages/estadisticas-del-contenido', ['slug' => 'estadisticas-del-contenido', 'status' => 'published', 'content' => $raw, 'content_format' => 'markdown']);
        $_SERVER['REQUEST_URI'] = '/paginas/estadisticas-del-contenido';
        $_SERVER['REQUEST_METHOD'] = 'GET';
        personalizacion_page_route();
        throw new RuntimeException('La ruta no se atendió');
    }
    // Sintaxis publicada `{{< … >}}`: mismo renderizador y mismo HTML que la antigua.
    $nuevo = '{{< content-stats-totales-por-anno >}}' . "\n\n"
        . '{{< content-stats-grafico-totales-anno >}}' . "\n\n"
        . '{{< content-stats-articulos-por-anno "2026" >}}';
    check(cms_apply_filters('theme_rendered_html', flux_markdown($nuevo))
        === cms_apply_filters('theme_rendered_html', flux_markdown($raw)), 'sintaxis nueva: mismo HTML que la antigua');
    $nuevoHtml = cms_apply_filters('theme_rendered_html', flux_markdown($nuevo));
    check(str_contains($nuevoHtml, 'class="kb-stats"') && !str_contains($nuevoHtml, '{{&lt;') && !str_contains($nuevoHtml, '{{<'),
        'sintaxis nueva renderizada sin restos');
    check(substr_count($nuevoHtml, '<p>') === 0, 'sintaxis nueva: sin párrafos vacíos alrededor');
    check(rtrim(cms_apply_filters('theme_rendered_html', flux_markdown('{{< content-stats-articulos-por-anno year="2026" >}}')))
        === rtrim(cms_apply_filters('theme_rendered_html', '[content-stats-articulos year="2026" /]')),
        'sintaxis nueva con year= equivalente a la antigua');
    check(rtrim(cms_apply_filters('theme_rendered_html', '<p>{{&lt; content-stats-totales-por-anno &gt;}}</p>'))
        === rtrim(cms_apply_filters('theme_rendered_html', '<p>[content-stats-totales /]</p>')), 'sintaxis nueva con entidades HTML equivalente');
    // Ejemplos, atributos y comentarios siguen siendo texto.
    $tokenNuevo = '{{< content-stats-totales-por-anno >}}';
    $literalNuevo = '<pre><code>' . htmlspecialchars($tokenNuevo, ENT_QUOTES) . '</code></pre>'
        . '<p>En línea <code>' . htmlspecialchars($tokenNuevo, ENT_QUOTES) . '</code> y escapado {{</* content-stats-totales-por-anno */>}}</p>'
        . '<a title="' . $tokenNuevo . '">ejemplo</a><!-- ' . $tokenNuevo . ' -->'
        . '<script>"' . $tokenNuevo . '"</script>';
    check(cms_apply_filters('theme_rendered_html', $literalNuevo) === $literalNuevo,
        'sintaxis nueva: bloques, código en línea, escapado, atributos y comentarios intactos');
    $mdLiterales = 'Ejemplo `' . $tokenNuevo . '` y {{</* content-stats-totales-por-anno */>}}' . "\n\n```text\n" . $tokenNuevo . "\n```\n";
    $htmlLiterales = cms_apply_filters('theme_rendered_html', flux_markdown($mdLiterales));
    check(!str_contains($htmlLiterales, 'kb-stats') && substr_count($htmlLiterales, 'content-stats-totales-por-anno') === 3,
        'sintaxis nueva: los ejemplos de Markdown no se ejecutan');
    foreach (['{{< content-stats-tendencia >}}', '{{< content-stats-articulos-por-anno >}}',
              '{{< content-stats-totales-por-anno "2026" >}}', '{{< content-stats-articulos-por-anno "2026" extra="x" >}}',
              '{{< content-stats-articulos-por-anno "26" >}}', '[content-stats-tendencia /]',
              '{{< content-stats-totales >}}'] as $desconocido) {
        check(kb_stats_filter($desconocido) === $desconocido, 'sintaxis nueva: conservado como texto ' . $desconocido);
    }
    check(kb_stats_normalize('{{< content-stats-totales-por-anno >}}') === '[content-stats-totales /]'
        && kb_stats_normalize('[content-stats-totales /]') === '[content-stats-totales /]', 'normalización a la forma canónica');
    // Recuento de palabras: la llamada activa no cuenta; la cita en código sí.
    check(!str_contains(kb_stats_strip_calls('a {{< content-stats-totales-por-anno >}} b'), 'content-stats'), 'recuento: llamada activa retirada');
    foreach (['<code>{{< content-stats-totales-por-anno >}}</code>', '`{{< content-stats-totales-por-anno >}}`',
              "```\n{{< content-stats-totales-por-anno >}}\n```"] as $cita) {
        check(kb_stats_strip_calls($cita) === $cita, 'recuento: cita en código conservada');
    }
    $base = kb_stats_get()['totals']['words'];
    fixture('articles/recuento-llamada', ['slug' => 'recuento-llamada', 'status' => 'published', 'created_at' => '2026-03-01',
        'content' => 'uno dos tres' . "\n\n" . '{{< content-stats-totales-por-anno >}}']);
    kb_stats_invalidate(); // el mtime del directorio tiene resolución de segundos
    $conLlamada = kb_stats_get()['totals']['words'] - $base;
    fixture('articles/recuento-cita', ['slug' => 'recuento-cita', 'status' => 'published', 'created_at' => '2026-03-02',
        'content' => 'uno dos tres' . "\n\n" . '<code>{{&lt; content-stats-totales-por-anno &gt;}}</code>']);
    kb_stats_invalidate();
    $conCita = kb_stats_get()['totals']['words'] - $base - $conLlamada;
    check($conLlamada === 3 && $conCita === 4, "recuento real: llamada activa fuera ({$conLlamada} palabras) y cita dentro ({$conCita})");
    $command = escapeshellarg(PHP_BINARY) . ' ' . escapeshellarg(__FILE__) . ' --route';
    exec($command, $lines, $status);
    check($status === 0 && substr_count(implode("\n", $lines), 'class="kb-stats"') === 3, '/paginas/estadisticas-del-contenido real');
    echo "$checks comprobaciones correctas.\n";
} catch (Throwable $e) {
    fwrite(STDERR, 'FALLO: ' . $e->getMessage() . "\n" . $e->getTraceAsString() . "\n");
    exit(1);
}
