<?php
/** Datos precalculados; sin índices de contenido potencialmente obsoletos. */
function kb_stats_path(): string {
    return CONTENT_PATH . '/estadisticas_contenido.json';
}

function kb_stats_read(string $path): array {
    if (is_link($path) || !is_file($path)) return [];
    $data = json_decode((string) @file_get_contents($path), true);
    return is_array($data) ? $data : [];
}

function kb_stats_empty(): array {
    return ['total' => 0, 'blog' => 0, 'notas' => 0, 'words' => 0];
}

// Dos hashes pequeños permiten detectar reclasificaciones, incluso sin hooks.
// El mtime de cada carpeta detecta importaciones y retiradas de archivos.
function kb_stats_article_dirs(): array {
    $dirs = [CONTENT_PATH . '/articles'];
    $config = kb_stats_read(CONTENT_PATH . '/secciones_config.json');
    foreach (is_array($config['sections'] ?? null) ? array_keys($config['sections']) : [] as $section) {
        if (!is_string($section) || $section === 'blog') continue;
        if (!preg_match('/^[a-z0-9]+(?:-[a-z0-9]+)*$/', $section)) continue;
        $dirs[] = CONTENT_PATH . '/' . $section;
    }
    return array_values(array_unique($dirs));
}

function kb_stats_source(): string {
    clearstatcache();
    $parts = [];
    foreach (kb_stats_article_dirs() as $dir) {
        $parts[] = (string) @filemtime($dir);
    }
    foreach (['secciones.json', 'secciones_config.json'] as $name) {
        $path = CONTENT_PATH . '/' . $name;
        $parts[] = is_file($path) && !is_link($path) ? (string) @hash_file('sha256', $path) : '';
    }
    return hash('sha256', implode('|', $parts));
}

/**
 * Retira del recuento las llamadas activas a la sintaxis publicada
 * `{{< content-stats-… >}}`. Las que aparecen dentro de bloques o de código en
 * línea se dejan intactas: son citas y siguen contando como hasta ahora, igual
 * que las de la sintaxis antigua recortadas por el patrón de corchetes.
 */
function kb_stats_strip_calls(string $text): string {
    if (!str_contains($text, 'content-stats-')) return $text;
    $call = '~\{\{\s*(?:<|&lt;)\s*content-stats-[^{}]*?(?:>|&gt;)\s*\}\}~';
    // Sin grupos de captura: cada trozo de código ocupa un único índice del split.
    $code = '~(<(?:pre|code)\b[^>]*>[\s\S]*?</(?:pre|code)>|```[\s\S]*?```|`[^`\n]+`)~i';
    $parts = preg_split($code, $text, -1, PREG_SPLIT_DELIM_CAPTURE);
    if ($parts === false) return $text;
    foreach ($parts as $i => &$part) {
        if ($i % 2) continue; // los trozos de código se conservan tal cual
        $part = preg_replace($call, ' ', $part) ?? $part;
    }
    return implode('', $parts);
}

function kb_stats_calculate(): array {
    $config = kb_stats_read(CONTENT_PATH . '/secciones_config.json');
    $map = kb_stats_read(CONTENT_PATH . '/secciones.json');
    $sections = is_array($config['sections'] ?? null) ? $config['sections'] : ['blog' => [], 'notas' => []];
    $default = $config['default'] ?? 'blog';
    if (!is_string($default) || !isset($sections[$default])) $default = 'blog';
    $result = ['schema_version' => 1, 'generated_at' => gmdate('c'), 'source' => kb_stats_source(),
        'totals' => kb_stats_empty(), 'active_years' => 0, 'years' => []];
    $paths = [];
    foreach (kb_stats_article_dirs() as $dir) {
        foreach (glob($dir . '/*.json') ?: [] as $path) {
            $paths[] = $path;
        }
    }
    foreach ($paths as $path) {
        if (is_link($path)) continue;
        $post = kb_stats_read($path);
        if (($post['status'] ?? '') !== 'published') continue;
        $slug = basename($path, '.json');
        $section = $map[$slug] ?? $default;
        if (!is_string($section) || !isset($sections[$section])) $section = $default;
        // Otras secciones se excluyen: los totales representan Blog + Notas.
        if (!in_array($section, ['blog', 'notas'], true)) continue;
        $date = $post['created_at'] ?? '';
        if (!is_string($date) || !preg_match('/\A([0-9]{4})-([0-9]{2})-([0-9]{2})(?:T| |\z)/', $date, $m)
            || !checkdate((int) $m[2], (int) $m[3], (int) $m[1])) continue;
        $year = $m[1];
        $month = (int) $m[2];
        if (!isset($result['years'][$year])) {
            $result['years'][$year] = kb_stats_empty() + ['months' => array_fill(1, 12, kb_stats_empty())];
        }
        $plain = is_string($post['content'] ?? null) ? $post['content'] : '';
        $plain = preg_replace('~<(script|style)\b[^>]*>.*?</\1>~is', ' ', $plain) ?? $plain;
        $plain = preg_replace('~\[content-stats-[^\]]*\]~', ' ', $plain) ?? $plain;
        $plain = kb_stats_strip_calls($plain);
        $plain = html_entity_decode(strip_tags(str_replace('<', ' <', $plain)), ENT_QUOTES | ENT_HTML5, 'UTF-8');
        $words = preg_match_all('/[\p{L}\p{N}]+(?:[\x{2019}\x{0027}-][\p{L}\p{N}]+)*/u', $plain) ?: 0;
        foreach ([$section, 'total'] as $key) {
            $result['totals'][$key]++;
            $result['years'][$year][$key]++;
            $result['years'][$year]['months'][$month][$key]++;
        }
        $result['totals']['words'] += $words;
        $result['years'][$year]['words'] += $words;
        $result['years'][$year]['months'][$month]['words'] += $words;
    }
    ksort($result['years'], SORT_NUMERIC);
    $result['active_years'] = count($result['years']);
    return $result;
}

function kb_stats_valid(array $data, string $source): bool {
    if (($data['schema_version'] ?? null) !== 1 || ($data['source'] ?? '') !== $source
        || !is_int($data['active_years'] ?? null) || !is_array($data['years'] ?? null)) return false;
    $validCounts = static function ($counts): bool {
        if (!is_array($counts)) return false;
        foreach (array_keys(kb_stats_empty()) as $key) {
            if (!is_int($counts[$key] ?? null) || $counts[$key] < 0) return false;
        }
        return true;
    };
    if (!$validCounts($data['totals'] ?? null)) return false;
    foreach ($data['years'] as $year => $counts) {
        if (!preg_match('/\A[0-9]{4}\z/', (string) $year) || !$validCounts($counts)
            || !is_array($counts['months'] ?? null) || count($counts['months']) !== 12) return false;
        for ($m = 1; $m <= 12; $m++) if (!$validCounts($counts['months'][$m] ?? null)) return false;
    }
    return true;
}

function kb_stats_get(): array {
    if (isset($GLOBALS['__kb_stats_cache'])) return $GLOBALS['__kb_stats_cache'];
    $path = kb_stats_path();
    $cached = kb_stats_read($path);
    if (kb_stats_valid($cached, kb_stats_source())) return $GLOBALS['__kb_stats_cache'] = $cached;
    // Serializar regeneraciones e invalidaciones; rename evita lecturas parciales.
    $lockPath = $path . '.lock';
    $lock = !is_link($lockPath) ? @fopen($lockPath, 'c') : false;
    if (!$lock || !flock($lock, LOCK_EX)) {
        if ($lock) fclose($lock);
        return $GLOBALS['__kb_stats_cache'] = kb_stats_calculate();
    }
    try {
        $cached = kb_stats_read($path);
        if (kb_stats_valid($cached, kb_stats_source())) return $GLOBALS['__kb_stats_cache'] = $cached;
        $data = kb_stats_calculate();
        $json = json_encode($data, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES);
        $tmp = tempnam(CONTENT_PATH, '.estadisticas-');
        if ($tmp !== false) {
            if ($json !== false && @file_put_contents($tmp, $json . "\n", LOCK_EX) === strlen($json) + 1) {
                @chmod($tmp, 0644);
                if (!@rename($tmp, $path)) error_log('[Estadisticas] No se pudo guardar la caché.');
            }
            if (is_file($tmp)) @unlink($tmp);
        }
        return $GLOBALS['__kb_stats_cache'] = $data;
    } finally {
        flock($lock, LOCK_UN);
        fclose($lock);
    }
}

// Ajuste de visibilidad del plugin. Se guarda aparte de la caché calculada y
// no la invalida: apagar o encender solo cambia lo que se muestra, no los datos.
function kb_stats_settings_path(): string {
    return CONTENT_PATH . '/estadisticas_config.json';
}

function kb_stats_settings(): array {
    $data = kb_stats_read(kb_stats_settings_path());
    // Sin archivo o sin la clave se mantiene el comportamiento anterior: visible.
    $enabled = array_key_exists('enabled', $data) ? $data['enabled'] !== false : true;
    return ['enabled' => $enabled];
}

function kb_stats_enabled(): bool {
    return kb_stats_settings()['enabled'];
}

function kb_stats_save_enabled(bool $enabled): bool {
    $path = kb_stats_settings_path();
    if (is_link($path)) return false;
    $json = json_encode(['enabled' => $enabled], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES);
    if ($json === false) return false;
    $tmp = tempnam(CONTENT_PATH, '.estadisticas-ajuste-');
    if ($tmp === false) return false;
    $escrito = @file_put_contents($tmp, $json . "\n", LOCK_EX);
    if ($escrito !== strlen($json) + 1) {
        if (is_file($tmp)) @unlink($tmp);
        return false;
    }
    @chmod($tmp, 0644);
    if (!@rename($tmp, $path)) {
        if (is_file($tmp)) @unlink($tmp);
        error_log('[Estadisticas] No se pudo guardar el ajuste de visibilidad.');
        return false;
    }
    return kb_stats_enabled() === $enabled;
}

function kb_stats_invalidate(): void {
    unset($GLOBALS['__kb_stats_cache']);
    $lockPath = kb_stats_path() . '.lock';
    $lock = !is_link($lockPath) ? @fopen($lockPath, 'c') : false;
    if ($lock && flock($lock, LOCK_EX)) {
        if (is_file(kb_stats_path()) || is_link(kb_stats_path())) @unlink(kb_stats_path());
        flock($lock, LOCK_UN);
    }
    if ($lock) fclose($lock);
    // Una regeneración al terminar el lote, después de los cambios de Secciones.
    if (empty($GLOBALS['kb_stats_pending'])) {
        $GLOBALS['kb_stats_pending'] = true;
        register_shutdown_function(static function (): void {
            if (is_dir(CONTENT_PATH . '/articles')) kb_stats_get();
        });
    }
}
