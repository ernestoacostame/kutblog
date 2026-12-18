<?php
function kb_stats_escape(string $value): string {
    return htmlspecialchars($value, ENT_QUOTES | ENT_SUBSTITUTE, 'UTF-8');
}

function kb_stats_styles(): string {
    return '<style>
.kb-stats{--ks-blog:var(--accent,#2563eb);--ks-notas:#b45309;color:inherit;margin:1.5rem 0;padding:1rem;border:1px solid var(--border,rgba(128,128,128,.22));background:rgba(128,128,128,.04);border-radius:8px;max-width:100%;box-sizing:border-box}
.kb-stats h2{font-size:1.2rem;margin:0 0 1rem}.kb-stats svg{display:block;width:100%;height:auto;color:inherit}.kb-stats .ks-scroll{overflow-x:auto}.kb-stats table{width:100%;border-collapse:collapse;font-variant-numeric:tabular-nums}.kb-stats th,.kb-stats td{padding:.5rem;text-align:right;border-bottom:1px solid rgba(128,128,128,.15)}.kb-stats th:first-child{text-align:left}.kb-stats caption{text-align:left;caption-side:top;padding:0 0 .75rem;color:inherit}.kb-stats .ks-blog{fill:var(--ks-blog)}.kb-stats .ks-notas{fill:var(--ks-notas)}.kb-stats text{fill:currentColor;font:12px system-ui,sans-serif}.kb-stats text.ks-value{font-size:12px;font-weight:600;font-variant-numeric:tabular-nums}.kb-stats .ks-legend{display:flex;gap:1.2rem;flex-wrap:wrap;font-size:.9rem}.kb-stats .ks-key{display:inline-block;width:.8em;height:.8em;margin-right:.4em;background:var(--ks-blog)}.kb-stats .ks-key-note{background:var(--ks-notas)}
@media(prefers-color-scheme:dark){.kb-stats{--ks-blog:var(--accent,#93c5fd);--ks-notas:#fbbf24}}
:root[data-theme="dark"] .kb-stats{--ks-blog:var(--accent,#93c5fd);--ks-notas:#fbbf24}:root[data-theme="light"] .kb-stats{--ks-blog:var(--accent,#2563eb);--ks-notas:#b45309}
</style>';
}

function kb_stats_chart(array $rows, string $title): string {
    if (!$rows) return '<p>Todavía no hay publicaciones.</p>';
    // Un SVG sin anchura mínima: etiquetas alternadas en series largas.
    $plot = 190; $base = 220;
    $max = max(1, ...array_map(static fn(array $row): int => max($row['blog'], $row['notas']), array_values($rows)));
    $step = 740 / count($rows); $bar = min(24, $step * .30);
    $svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 280" role="img" aria-label="' . kb_stats_escape($title) . '"><title>' . kb_stats_escape($title) . '</title>';
    foreach ([0, .5, 1] as $fraction) {
        $y = $base - $plot * $fraction;
        $svg .= '<path d="M45 ' . $y . 'H790" stroke="rgba(128,128,128,0.15)"/><text x="40" y="' . ($y + 4) . '" text-anchor="end">' . (int) ceil($max * $fraction) . '</text>';
    }
    $i = 0;
    foreach ($rows as $label => $row) {
        $x = 50 + $step * ($i + .5);
        foreach (['blog' => -1, 'notas' => 0] as $section => $offset) {
            $h = round($row[$section] / $max * $plot, 2);
            $svg .= '<rect class="ks-' . $section . '" x="' . round($x + $offset * $bar, 2) . '" y="' . ($base - $h) . '" width="' . round($bar - 1, 2) . '" height="' . $h . '"><title>' . kb_stats_escape((string) $label . ' · ' . ucfirst($section) . ': ' . $row[$section]) . '</title></rect>';
            if ($row[$section] > 0) {
                $svg .= '<text class="ks-value" x="' . round($x + $offset * $bar + ($bar - 1) / 2, 2)
                    . '" y="' . ($base - $h - 6) . '" text-anchor="middle">' . (int) $row[$section] . '</text>';
            }
        }
        if ($i % max(1, (int) ceil(count($rows) / 16)) === 0) {
            $svg .= '<text x="' . round($x, 2) . '" y="244" text-anchor="middle">' . kb_stats_escape((string) $label) . '</text>';
        }
        $i++;
    }
    return $svg . '</svg><p class="ks-legend"><span><i class="ks-key" aria-hidden="true"></i>Artículos (Blog)</span><span><i class="ks-key ks-key-note" aria-hidden="true"></i>Notas</span></p>';
}

function kb_stats_render(string $kind, ?string $year = null): string {
    if ($kind === 'articulos' && ($year === null || !preg_match('/\A[0-9]{4}\z/', $year))) return '';
    $data = kb_stats_get();
    $html = kb_stats_styles() . '<section class="kb-stats">';
    if ($kind === 'totales') {
        $html .= '<h2>Estadísticas del contenido</h2><div class="ks-scroll"><table><caption>Resumen de Blog y Notas</caption><tbody>';
        $rows = ['Publicaciones' => $data['totals']['total'], 'Artículos (Blog)' => $data['totals']['blog'], 'Notas' => $data['totals']['notas'], 'Años activos' => $data['active_years'], 'Palabras (aproximadas)' => $data['totals']['words']];
        foreach ($rows as $label => $count) $html .= '<tr><th scope="row">' . kb_stats_escape($label) . '</th><td>' . (int) $count . '</td></tr>';
        $html .= '</tbody></table></div>';
    } elseif ($kind === 'grafico') {
        $html .= '<h2>Evolución anual</h2>' . kb_stats_chart($data['years'], 'Publicaciones por año');
    } else {
        $names = [1 => 'Enero', 'Febrero', 'Marzo', 'Abril', 'Mayo', 'Junio', 'Julio', 'Agosto', 'Septiembre', 'Octubre', 'Noviembre', 'Diciembre'];
        $months = $data['years'][$year]['months'] ?? array_fill(1, 12, kb_stats_empty());
        $short = [];
        foreach ($names as $m => $name) { $short[substr($name, 0, 3)] = $months[$m]; }
        $title = 'Publicaciones de ' . $year;
        $html .= '<h2>' . kb_stats_escape($title) . '</h2>' . kb_stats_chart($short, $title);
    }
    return $html . '</section>';
}

/** Nombre publicado (sintaxis Hugo) de cada shortcode y alias antiguo de KutBlog. */
function kb_stats_shortcodes(): array {
    return [
        'content-stats-totales-por-anno'     => ['kind' => 'totales',   'alias' => 'content-stats-totales'],
        'content-stats-grafico-totales-anno' => ['kind' => 'grafico',   'alias' => 'content-stats-grafico'],
        'content-stats-articulos-por-anno'   => ['kind' => 'articulos', 'alias' => 'content-stats-articulos'],
    ];
}

/** Tipo de estadística de un nombre registrado o de su alias; cadena vacía si no consta. */
function kb_stats_kind(string $name): string {
    foreach (kb_stats_shortcodes() as $new => $meta) {
        if ($name === $new || $name === $meta['alias']) return $meta['kind'];
    }
    return '';
}

/**
 * Convierte la sintaxis publicada `{{< … >}}` (y su forma escapada por HTML,
 * `{{&lt; … &gt;}}`) en la forma canónica que ya reconoce el filtro. Solo toca
 * los nombres publicados: la sintaxis antigua sigue usando sus nombres cortos y
 * un shortcode desconocido o inválido sigue siendo texto.
 */
function kb_stats_normalize(string $text): string {
    if (!str_contains($text, 'content-stats-')) return $text;
    $names = [];
    foreach (array_keys(kb_stats_shortcodes()) as $new) $names[] = preg_quote($new, '~');
    $pattern = '~\{\{\s*(?:<|&lt;)\s*(' . implode('|', $names) . ')\s*(?:,?\s*(?:year\s*=\s*)?(["\'])([0-9]{4})\2)?\s*(?:>|&gt;)\s*\}\}~';
    $normalized = preg_replace_callback($pattern, static function (array $m): string {
        $kind = kb_stats_kind($m[1]);
        if (($m[3] ?? '') !== '') {
            // Mismo criterio que la forma antigua: solo el shortcode por año toma el año.
            return $kind === 'articulos' ? '[content-stats-articulos year="' . $m[3] . '" /]' : $m[0];
        }
        // Sin año, el shortcode por año no es válido y se conserva como texto.
        if ($kind === '' || $kind === 'articulos') return $m[0];
        return $kind === 'totales' ? '[content-stats-totales /]' : '[content-stats-grafico /]';
    }, $text);
    return $normalized ?? $text;
}

/** Filtra texto de HTML ya renderizado; preserva atributos y ejemplos de código. */
function kb_stats_filter_existing(string $html): string {
    if (!str_contains($html, 'content-stats-')) return $html;
    // Ajuste de Personalización: apagado, los shortcodes válidos se retiran del
    // HTML emitido. El contenido guardado y la caché no se tocan.
    $enabled = kb_stats_enabled();
    $token = '\[content-stats-(?:totales|grafico)\s*/\]|\[content-stats-articulos\s+year\s*=\s*(?:"[0-9]{4}"|\x27[0-9]{4}\x27)\s*/\]';
    // Proteger bloques completos antes de quitar los <p> añadidos por Markdown.
    $protected = implode('|', array_map(static fn(string $tag): string => '<' . $tag . '\b[^>]*>.*?</' . $tag . '\s*>', ['pre', 'code', 'script', 'style', 'textarea']));
    $parts = preg_split('~(' . $protected . '|<!--[\s\S]*?-->)~is', $html, -1, PREG_SPLIT_DELIM_CAPTURE);
    foreach ($parts as $i => &$part) {
        if ($i % 2) continue;
        // Solo una etiqueta HTML empieza por letra, «/», «!» o «?»: así un
        // token `{{< … >}}` no se confunde con una etiqueta al partir el texto.
        $nodes = preg_split('~(<[a-zA-Z\/!?](?:[^>"\']|"[^"]*"|\'[^\']*\')*>)~s', $part, -1, PREG_SPLIT_DELIM_CAPTURE);
        foreach ($nodes as $j => &$node) {
            if ($j % 2) continue;
            $node = kb_stats_normalize($node);
            if (($nodes[$j - 1] ?? '') === '<p>' && ($nodes[$j + 1] ?? '') === '</p>'
                && preg_match('~\A\s*(?:(?:' . $token . ')\s*)+\z~', $node)) {
                $nodes[$j - 1] = $nodes[$j + 1] = '';
            }
            $node = preg_replace_callback('~\[content-stats-(totales|grafico)\s*/\]|\[content-stats-(articulos)\s+year\s*=\s*(["\x27])([0-9]{4})\3\s*/\]~',
                static fn(array $m): string => $enabled
                    ? kb_stats_render($m[1] !== '' ? $m[1] : 'articulos', $m[4] ?? null)
                    : '', $node) ?? $node;
        }
        unset($node);
        $part = implode('', $nodes);
    }
    unset($part);
    $output = implode('', $parts);
    $style = kb_stats_styles();
    $position = strpos($output, $style);
    return $position === false ? $output : substr_replace(str_replace($style, '', $output), $style, $position, 0);
}

/** Serie de totales mensuales (Blog + Notas), una línea por año. */
function kb_stats_monthly_history(array $years): string {
    $title = 'Publicaciones al mes a lo largo de los años';
    $html = '<section class="kb-stats"><h2>' . $title . '</h2>';
    if (!$years) return $html . '<p>Todavía no hay publicaciones.</p></section>';

    $months = ['Ene', 'Feb', 'Mar', 'Abr', 'May', 'Jun', 'Jul', 'Ago', 'Sep', 'Oct', 'Nov', 'Dic'];
    $series = [];
    $peak = 0;
    foreach ($years as $year => $data) {
        for ($month = 1; $month <= 12; $month++) {
            $counts = $data['months'][$month] ?? [];
            $total = (int) ($counts['blog'] ?? 0) + (int) ($counts['notas'] ?? 0);
            $series[$year][] = $total;
            $peak = max($peak, $total);
        }
    }

    $step = max(1, (int) ceil($peak / 4));
    $svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 250" role="img" aria-label="'
        . $title . '"><title>' . $title . '</title>';
    for ($tick = 0; $tick <= 4; $tick++) {
        $y = 212 - $tick * 46;
        $svg .= '<path d="M44 ' . $y . 'H770" stroke="currentColor" opacity=".15"/>'
            . '<text x="39" y="' . ($y + 4) . '" text-anchor="end">' . ($tick * $step) . '</text>';
    }
    foreach ($months as $index => $month) {
        $svg .= '<text x="' . (48 + $index * 65) . '" y="237" text-anchor="middle">' . $month . '</text>';
    }

    $legend = '<ul style="display:flex;flex-wrap:wrap;gap:.5rem 1.25rem;list-style:none;padding:0">';
    $table = '<details><summary>Ver cifras por año y mes</summary><div class="ks-scroll"><table><thead>'
        . '<tr><th scope="col">Año</th>';
    foreach ($months as $month) $table .= '<th scope="col">' . $month . '</th>';
    $table .= '</tr></thead><tbody>';

    $i = 0;
    foreach ($series as $year => $totals) {
        $label = kb_stats_escape((string) $year);
        $color = 'hsl(' . (($i * 137 + 220) % 360) . ', 72%, 48%)';
        $dash = ['', '6 3', '2 3', '9 3 2 3'][$i % 4];
        $points = [];
        $table .= '<tr><th scope="row">' . $label . '</th>';
        foreach ($totals as $index => $total) {
            $points[] = (48 + $index * 65) . ',' . round(212 - 46 * $total / $step, 2);
            $table .= '<td>' . $total . '</td>';
        }
        $table .= '</tr>';
        $svg .= '<polyline fill="none" stroke="' . $color . '" stroke-width="2.5"'
            . ($dash === '' ? '' : ' stroke-dasharray="' . $dash . '"')
            . ' points="' . implode(' ', $points) . '"><title>' . $label . '</title></polyline>';
        $legend .= '<li><svg aria-hidden="true" viewBox="0 0 28 12" '
            . 'style="display:inline-block;width:1.75em;height:.75em;margin-right:.3em">'
            . '<path d="M0 6H28" stroke="' . $color . '" stroke-width="3"'
            . ($dash === '' ? '' : ' stroke-dasharray="' . $dash . '"')
            . '/></svg>' . $label . '</li>';
        $i++;
    }
    return $html . $svg . '</svg>' . $legend . '</ul>' . $table . '</tbody></table></div></details></section>';
}

function kb_stats_filter(string $html): string {
    $html = kb_stats_filter_existing($html);
    if (!str_contains($html, 'content-stats-resumen-por-tipo')) return $html;
    $pattern = <<<'REGEX'
~(?:<!--.*?-->|<(pre|code|script|style|textarea)\b[^>]*>.*?</\1\s*>)(*SKIP)(*F)|<p>\s*\{\{(?:<|&lt;)\s*content-stats-resumen-por-tipo(?:\h+(?:"publicaciones"|&quot;publicaciones&quot;))?\s*(?:>|&gt;)\}\}\s*</p>|<(?:[^>"']|"[^"]*"|'[^']*')+>(*SKIP)(*F)~is
REGEX;
    $summary = null;
    $rendered = preg_replace_callback($pattern, static function () use (&$summary): string {
        if (!kb_stats_enabled()) return '';
        return $summary ??= kb_stats_monthly_history(kb_stats_get()['years']);
    }, $html, -1, $count);
    if (!$count || $rendered === null || $summary === null) return $rendered ?? $html;
    $styles = kb_stats_styles();
    return str_contains($rendered, $styles) ? $rendered : $styles . $rendered;
}
