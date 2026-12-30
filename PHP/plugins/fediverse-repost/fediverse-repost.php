<?php
defined('ROOT_PATH') || exit;

/**
 * Plugin: Fediverso (Republicar Artículos)
 * Programa y envía toots al Fediverso con artículos ya publicados previamente.
 */

function fr_data_file(): string {
    return CONTENT_PATH . '/fediverse_repost.json';
}

function fr_lock_file(): string {
    return CONTENT_PATH . '/fediverse_repost.lock';
}

function fr_last_run_file(): string {
    return CONTENT_PATH . '/fediverse_repost_last_run.txt';
}

function fr_default_data(): array {
    return [
        'rules' => [],
        'queue' => [],
    ];
}

function fr_load_data(): array {
    $file = fr_data_file();
    if (!is_file($file)) {
        return fr_default_data();
    }
    $raw = @file_get_contents($file);
    $data = json_decode((string)$raw, true);
    if (!is_array($data)) {
        return fr_default_data();
    }
    if (!isset($data['rules']) || !is_array($data['rules'])) {
        $data['rules'] = [];
    }
    if (!isset($data['queue']) || !is_array($data['queue'])) {
        $data['queue'] = [];
    }
    return $data;
}

function fr_save_data(array $data): bool {
    $dir = dirname(fr_data_file());
    if (!is_dir($dir)) {
        @mkdir($dir, 0755, true);
    }
    // Keep at most 200 historical (non-pending) items so JSON stays compact
    $pending = [];
    $history = [];
    foreach ($data['queue'] ?? [] as $item) {
        if (($item['status'] ?? 'pending') === 'pending') {
            $pending[] = $item;
        } else {
            $history[] = $item;
        }
    }
    usort($pending, static fn(array $a, array $b): int => strcmp((string)($a['scheduled_at'] ?? ''), (string)($b['scheduled_at'] ?? '')));
    usort($history, static fn(array $a, array $b): int => strcmp((string)($b['sent_at'] ?? $b['scheduled_at'] ?? ''), (string)($a['sent_at'] ?? $a['scheduled_at'] ?? '')));
    $history = array_slice($history, 0, 200);
    $data['queue'] = array_merge($pending, $history);

    $json = json_encode($data, JSON_PRETTY_PRINT | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES);
    return $json !== false && @file_put_contents(fr_data_file(), $json . "\n", LOCK_EX) !== false;
}

function fr_ensure_content_loaded(): void {
    if (!function_exists('get_content_index')) {
        require_once ROOT_PATH . '/core/content.php';
    }
}

/**
 * Detecta qué backend del Fediverso está activo y listo en KutBlog.
 * @return array{backend: string, label: string, ready: bool, detail: string}
 */
function fr_fediverse_backend(): array {
    if (cms_plugin_is_active('fediverse')) {
        $apFile = ROOT_PATH . '/plugins/fediverse/activitypub.php';
        if (is_file($apFile)) {
            require_once $apFile;
        }
        $enabled = function_exists('ap_is_enabled') ? ap_is_enabled() : true;
        return [
            'backend' => 'fediverse',
            'label'   => 'Fediverso (Instancia / ActivityPub)',
            'ready'   => $enabled,
            'detail'  => $enabled ? 'Listo para enviar notas ActivityPub a tus seguidores.' : 'El plugin Fediverso (Instancia) está activo pero deshabilitado en sus opciones.',
        ];
    }

    if (cms_plugin_is_active('fediverse-account')) {
        $faFile = ROOT_PATH . '/plugins/fediverse-account/fediverse-account.php';
        if (is_file($faFile)) {
            require_once $faFile;
        }
        $cfg = function_exists('fa_config') ? fa_config() : [];
        $inst = trim((string)($cfg['instance_url'] ?? ''));
        $tok  = trim((string)($cfg['access_token'] ?? ''));
        $acct = trim((string)($cfg['account_acct'] ?? ''));
        $ready = ($inst !== '' && $tok !== '');
        return [
            'backend' => 'fediverse-account',
            'label'   => 'Fediverso (Cuenta Mastodon / KutSocial)',
            'ready'   => $ready,
            'detail'  => $ready
                ? ('Conectado a ' . ($acct !== '' ? $acct : $inst))
                : 'Falta configurar la URL de instancia o el Access Token en Fediverso (Cuenta).',
        ];
    }

    return [
        'backend' => 'none',
        'label'   => 'Ninguno',
        'ready'   => false,
        'detail'  => 'Activa y configura "Fediverso (Cuenta)" o "Fediverso (Instancia)" en Plugins para poder enviar toots.',
    ];
}

/**
 * Envía un artículo ya publicado al Fediverso.
 * @return array{ok: bool, url?: string, error?: string}
 */
function fr_send_post(array $post, string $customPrefix = ''): array {
    if (($post['status'] ?? '') !== 'published') {
        return ['ok' => false, 'error' => 'El artículo ya no está publicado.'];
    }

    $info = fr_fediverse_backend();
    if (!$info['ready']) {
        return ['ok' => false, 'error' => $info['detail']];
    }

    $prefix = trim($customPrefix);

    if ($info['backend'] === 'fediverse') {
        $apPost = $post;
        if ($prefix !== '') {
            $apPost['title'] = $prefix . ' — ' . ($apPost['title'] ?? '');
        }
        ap_publish_article($apPost, true);
        return ['ok' => true, 'url' => rtrim((string)base_url(), '/') . '/article/' . rawurlencode((string)($post['slug'] ?? ''))];
    }

    if ($info['backend'] === 'fediverse-account') {
        if ($prefix === '') {
            return fa_publish_article($post, true);
        }

        $cfg  = fa_config();
        $inst = rtrim((string)$cfg['instance_url'], '/');
        $tok  = trim((string)$cfg['access_token']);
        $plain = static fn(string $s): string => trim((string)preg_replace('/\s+/u', ' ', html_entity_decode(strip_tags($s), ENT_QUOTES | ENT_HTML5, 'UTF-8')));
        $title   = $plain((string)($post['title'] ?? ''));
        $excerpt = $plain((string)($post['excerpt'] ?? ''));
        $link    = rtrim((string)base_url(), '/') . '/article/' . rawurlencode((string)($post['slug'] ?? ''));

        $body = $prefix . "\n\n" . $title;
        if ($excerpt !== '' && $excerpt !== $title) {
            $body .= "\n\n" . $excerpt;
        }
        if (mb_strlen($body) > 440) {
            $body = rtrim(mb_substr($body, 0, 439)) . '…';
        }
        $statusText = trim($body) . "\n\n" . $link;

        $payload = [
            'status'     => $statusText,
            'visibility' => $cfg['visibility'] ?? 'public',
        ];
        if (!empty($post['featured_image'])) {
            $mediaId = fa_upload_featured_image($inst, $tok, (string)$post['featured_image'], $title);
            if ($mediaId) {
                $payload['media_ids'] = [$mediaId];
            }
        }
        $res = fa_http_request($inst . '/api/v1/statuses', 'POST', [
            'Authorization: Bearer ' . $tok,
            'Content-Type: application/json',
            'Accept: application/json',
        ], json_encode($payload, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES));

        $json = json_decode($res['body'], true);
        if ($res['code'] >= 200 && $res['code'] < 300 && !empty($json['url'])) {
            return ['ok' => true, 'url' => (string)$json['url']];
        }
        return ['ok' => false, 'error' => $json['error'] ?? ('HTTP ' . $res['code'])];
    }

    return ['ok' => false, 'error' => 'No hay backend del Fediverso disponible.'];
}

function fr_normalize_time(string $raw, string $fallback = '09:00'): string {
    $raw = trim($raw);
    if (preg_match('/^([01]?\d|2[0-3]):([0-5]\d)$/', $raw, $m)) {
        return sprintf('%02d:%02d', (int)$m[1], (int)$m[2]);
    }
    return $fallback;
}

function fr_parse_fixed_times(string $raw): array {
    $parts = preg_split('/[\s,;]+/', trim($raw)) ?: [];
    $times = [];
    foreach ($parts as $p) {
        $p = trim($p);
        if ($p === '') continue;
        if (preg_match('/^([01]?\d|2[0-3]):([0-5]\d)$/', $p, $m)) {
            $times[] = sprintf('%02d:%02d', (int)$m[1], (int)$m[2]);
        }
    }
    $times = array_values(array_unique($times));
    return !empty($times) ? $times : ['09:00'];
}

function fr_sanitize_rule(array $input, ?array $existing = null): array {
    $nowIso = date('c');
    $period = in_array($input['period'] ?? '', ['day', 'week', 'month', 'year'], true)
        ? $input['period'] : 'day';
    $rangeMode = in_array($input['date_range_mode'] ?? '', ['all', 'last', 'older_than', 'between'], true)
        ? $input['date_range_mode'] : 'all';
    $rangeUnit = in_array($input['range_unit'] ?? '', ['days', 'months', 'years'], true)
        ? $input['range_unit'] : 'months';
    $timeMode = in_array($input['time_mode'] ?? '', ['fixed', 'random'], true)
        ? $input['time_mode'] : 'random';
    $selectionMode = in_array($input['selection_mode'] ?? '', ['random', 'oldest_first', 'newest_first'], true)
        ? $input['selection_mode'] : 'random';

    $fixedRaw = is_array($input['fixed_times'] ?? null)
        ? implode(', ', $input['fixed_times'])
        : (string)($input['fixed_times'] ?? '09:00');
    $fixedTimes = fr_parse_fixed_times($fixedRaw);

    $randStart = fr_normalize_time((string)($input['random_start'] ?? '08:00'), '08:00');
    $randEnd   = fr_normalize_time((string)($input['random_end'] ?? '22:00'), '22:00');
    if ($randStart > $randEnd) {
        [$randStart, $randEnd] = [$randEnd, $randStart];
    }

    return [
        'id'                    => $existing['id'] ?? ('rule_' . bin2hex(random_bytes(5))),
        'name'                  => trim((string)($input['name'] ?? '')) ?: 'Regla sin título',
        'enabled'               => !empty($input['enabled']),
        'quantity'              => max(1, min(100, (int)($input['quantity'] ?? 1))),
        'period'                => $period,
        'date_range_mode'       => $rangeMode,
        'range_value'           => max(1, min(3650, (int)($input['range_value'] ?? 1))),
        'range_unit'            => $rangeUnit,
        'date_from'             => preg_match('/^\d{4}-\d{2}-\d{2}$/', (string)($input['date_from'] ?? '')) ? (string)$input['date_from'] : '',
        'date_to'               => preg_match('/^\d{4}-\d{2}-\d{2}$/', (string)($input['date_to'] ?? '')) ? (string)$input['date_to'] : '',
        'time_mode'             => $timeMode,
        'fixed_times'           => $fixedTimes,
        'random_start'          => $randStart,
        'random_end'            => $randEnd,
        'selection_mode'        => $selectionMode,
        'avoid_repeat_days'     => max(0, min(3650, (int)($input['avoid_repeat_days'] ?? 30))),
        'custom_prefix'         => trim((string)($input['custom_prefix'] ?? '')),
        'created_at'            => $existing['created_at'] ?? $nowIso,
        'updated_at'            => $nowIso,
        'last_generated_period' => $existing['last_generated_period'] ?? '',
    ];
}

function fr_period_key(string $period, ?int $now = null): string {
    $now ??= time();
    return match ($period) {
        'week'  => date('o-\WW', $now),
        'month' => date('Y-m', $now),
        'year'  => date('Y', $now),
        default => date('Y-m-d', $now),
    };
}

/**
 * Filtra artículos publicados que coinciden con el rango de fechas de la regla.
 */
function fr_filter_articles_for_rule(array $rule, ?int $now = null): array {
    fr_ensure_content_loaded();
    $now ??= time();
    $items = get_content_index('articles', false);
    $mode  = $rule['date_range_mode'] ?? 'all';
    $val   = max(1, (int)($rule['range_value'] ?? 1));
    $unit  = $rule['range_unit'] ?? 'months';

    $cutoff = null;
    if ($mode === 'last' || $mode === 'older_than') {
        $cutoff = strtotime("-{$val} {$unit}", $now);
    }
    $fromTs = !empty($rule['date_from']) ? strtotime($rule['date_from'] . ' 00:00:00') : null;
    $toTs   = !empty($rule['date_to']) ? strtotime($rule['date_to'] . ' 23:59:59') : null;

    $matched = [];
    foreach ($items as $item) {
        if (($item['status'] ?? 'draft') !== 'published') {
            continue;
        }
        $ts = strtotime((string)($item['created_at'] ?? ''));
        if (!$ts) {
            continue;
        }
        // Only previously published articles (not future-dated)
        if ($ts > $now) {
            continue;
        }
        if ($mode === 'last' && $cutoff !== false && $ts < $cutoff) {
            continue;
        }
        if ($mode === 'older_than' && $cutoff !== false && $ts > $cutoff) {
            continue;
        }
        if ($mode === 'between') {
            if ($fromTs && $ts < $fromTs) continue;
            if ($toTs && $ts > $toTs) continue;
        }
        $matched[] = $item;
    }

    return $matched;
}

function fr_pick_articles(array $candidates, int $needed, array $rule, array $queue, ?int $now = null): array {
    if (empty($candidates) || $needed <= 0) {
        return [];
    }
    $now ??= time();
    $avoidDays = max(0, (int)($rule['avoid_repeat_days'] ?? 30));
    $avoidCutoff = $avoidDays > 0 ? ($now - ($avoidDays * 86400)) : 0;

    $pendingSlugs = [];
    $recentBlocked = [];
    $lastSentMap = [];
    foreach ($queue as $q) {
        $slug = (string)($q['slug'] ?? '');
        if ($slug === '') continue;
        if (($q['status'] ?? '') === 'pending') {
            $pendingSlugs[$slug] = true;
        } elseif (($q['status'] ?? '') === 'sent') {
            $sentTs = strtotime((string)($q['sent_at'] ?? $q['scheduled_at'] ?? ''));
            if ($sentTs) {
                $lastSentMap[$slug] = max($lastSentMap[$slug] ?? 0, $sentTs);
                if ($avoidDays > 0 && $sentTs >= $avoidCutoff) {
                    $recentBlocked[$slug] = true;
                }
            }
        }
    }

    $fresh = [];
    $cooled = [];
    foreach ($candidates as $c) {
        $slug = (string)($c['slug'] ?? '');
        if ($slug === '' || isset($pendingSlugs[$slug])) continue;
        if (!isset($recentBlocked[$slug])) {
            $fresh[] = $c;
        } else {
            $cooled[] = $c;
        }
    }

    $selMode = $rule['selection_mode'] ?? 'random';
    if ($selMode === 'oldest_first') {
        usort($fresh, static fn(array $a, array $b): int => strcmp((string)($a['created_at'] ?? ''), (string)($b['created_at'] ?? '')));
    } elseif ($selMode === 'newest_first') {
        usort($fresh, static fn(array $a, array $b): int => strcmp((string)($b['created_at'] ?? ''), (string)($a['created_at'] ?? '')));
    } else {
        shuffle($fresh);
    }

    $picked = [];
    $used = [];
    foreach ($fresh as $c) {
        if (count($picked) >= $needed) break;
        $slug = (string)($c['slug'] ?? '');
        if (isset($used[$slug])) continue;
        $used[$slug] = true;
        $picked[] = $c;
    }

    // If not enough fresh articles remain, fall back to least-recently-sent (LRU)
    // non-pending articles instead of reshuffling everything randomly.
    if (count($picked) < $needed && !empty($cooled)) {
        usort($cooled, static function (array $a, array $b) use ($lastSentMap): int {
            $ta = $lastSentMap[(string)($a['slug'] ?? '')] ?? 0;
            $tb = $lastSentMap[(string)($b['slug'] ?? '')] ?? 0;
            if ($ta !== $tb) return $ta <=> $tb;
            return strcmp((string)($a['created_at'] ?? ''), (string)($b['created_at'] ?? ''));
        });
        foreach ($cooled as $c) {
            if (count($picked) >= $needed) break;
            $slug = (string)($c['slug'] ?? '');
            if (isset($used[$slug])) continue;
            $used[$slug] = true;
            $picked[] = $c;
        }
    }

    // Final safety net only if fewer unique candidates exist than needed.
    if (count($picked) < $needed) {
        $all = $candidates;
        usort($all, static function (array $a, array $b) use ($lastSentMap): int {
            return ($lastSentMap[(string)($a['slug'] ?? '')] ?? 0) <=> ($lastSentMap[(string)($b['slug'] ?? '')] ?? 0);
        });
        $count = count($all);
        for ($i = 0; count($picked) < $needed; $i++) {
            $picked[] = $all[$i % $count];
        }
    }
    return $picked;
}

function fr_pick_time_hm(array $rule, int $slotIndex): string {
    if (($rule['time_mode'] ?? 'random') === 'fixed') {
        $times = $rule['fixed_times'] ?? ['09:00'];
        if (empty($times)) $times = ['09:00'];
        return $times[$slotIndex % count($times)];
    }

    $startParts = explode(':', fr_normalize_time((string)($rule['random_start'] ?? '08:00'), '08:00'));
    $endParts   = explode(':', fr_normalize_time((string)($rule['random_end'] ?? '22:00'), '22:00'));
    $minMins = ((int)$startParts[0] * 60) + (int)$startParts[1];
    $maxMins = ((int)$endParts[0] * 60) + (int)$endParts[1];
    if ($maxMins < $minMins) {
        [$minMins, $maxMins] = [$maxMins, $minMins];
    }
    $randMin = random_int($minMins, $maxMins);
    return sprintf('%02d:%02d', intdiv($randMin, 60), $randMin % 60);
}

/**
 * Genera los toots programados para el periodo actual de una regla.
 */
function fr_generate_for_rule(array &$data, array &$rule, bool $clearPendingForRule = false, ?int $now = null): int {
    $now ??= time();
    $ruleId = $rule['id'];

    if ($clearPendingForRule) {
        $data['queue'] = array_values(array_filter(
            $data['queue'],
            static fn(array $q): bool => !(($q['rule_id'] ?? '') === $ruleId && ($q['status'] ?? '') === 'pending')
        ));
    }

    if (empty($rule['enabled'])) {
        return 0;
    }

    $candidates = fr_filter_articles_for_rule($rule, $now);
    if (empty($candidates)) {
        $rule['last_generated_period'] = fr_period_key($rule['period'], $now);
        return 0;
    }

    $qty    = max(1, (int)($rule['quantity'] ?? 1));
    $period = $rule['period'] ?? 'day';
    $picked = fr_pick_articles($candidates, $qty, $rule, $data['queue'], $now);

    $todayStart = strtotime(date('Y-m-d 00:00:00', $now));
    $periodEnd = match ($period) {
        'week'  => strtotime('sunday this week 23:59:59', $now),
        'month' => strtotime(date('Y-m-t 23:59:59', $now)),
        'year'  => strtotime(date('Y-12-31 23:59:59', $now)),
        default => strtotime(date('Y-m-d 23:59:59', $now)),
    };

    $totalDays = max(1, (int)floor(($periodEnd - $todayStart) / 86400) + 1);
    $added = 0;

    for ($i = 0; $i < $qty; $i++) {
        $article = $picked[$i];
        if ($period === 'day') {
            $dayOffset = 0;
        } else {
            $dayOffset = (int)floor(($i * $totalDays) / $qty);
        }

        $targetDate = date('Y-m-d', strtotime("+{$dayOffset} days", $todayStart));
        $hm = fr_pick_time_hm($rule, $i);
        $scheduledTs = strtotime("{$targetDate} {$hm}:00");

        // If a fixed or random time for today has already passed, push it to the next day for 'day' period
        // or 2 minutes from now if within the same multi-day period
        if ($scheduledTs < $now) {
            if ($period === 'day') {
                $targetDate = date('Y-m-d', strtotime('+1 day', $todayStart));
                $scheduledTs = strtotime("{$targetDate} {$hm}:00");
            } else {
                $scheduledTs = $now + (($i + 1) * 120);
            }
        }

        $data['queue'][] = [
            'id'           => 'toot_' . bin2hex(random_bytes(5)),
            'rule_id'      => $ruleId,
            'slug'         => (string)$article['slug'],
            'title'        => (string)($article['title'] ?? $article['slug']),
            'scheduled_at' => date('Y-m-d H:i:s', $scheduledTs),
            'status'       => 'pending',
            'sent_at'      => '',
            'toot_url'     => '',
            'error'        => '',
        ];
        $added++;
    }

    $rule['last_generated_period'] = fr_period_key($period, $now);
    return $added;
}

/**
 * Procesa la generación periódica y envía los toots cuya hora ya llegó.
 * @return array{generated: int, sent: int, failed: int}
 */
function fr_run_due_queue(int $limit = 5): array {
    $result = ['generated' => 0, 'sent' => 0, 'failed' => 0];
    $lockFp = @fopen(fr_lock_file(), 'c+');
    if (!$lockFp) {
        return $result;
    }
    if (!@flock($lockFp, LOCK_EX | LOCK_NB)) {
        @fclose($lockFp);
        return $result;
    }

    try {
        fr_ensure_content_loaded();
        $data = fr_load_data();
        $now = time();
        $changed = false;

        // 1. Auto-generate for new periods
        foreach ($data['rules'] as &$rule) {
            if (empty($rule['enabled'])) continue;
            $key = fr_period_key((string)($rule['period'] ?? 'day'), $now);
            if (($rule['last_generated_period'] ?? '') !== $key) {
                $result['generated'] += fr_generate_for_rule($data, $rule, false, $now);
                $changed = true;
            }
        }
        unset($rule);

        // 2. Map rules by ID for custom_prefix lookup
        $rulesById = [];
        foreach ($data['rules'] as $r) {
            $rulesById[$r['id']] = $r;
        }

        // 3. Send due pending items
        $processed = 0;
        foreach ($data['queue'] as &$item) {
            if ($processed >= $limit) break;
            if (($item['status'] ?? '') !== 'pending') continue;
            $schedTs = strtotime((string)($item['scheduled_at'] ?? ''));
            if (!$schedTs || $schedTs > $now) continue;

            $processed++;
            $changed = true;
            $post = get_content('articles', (string)($item['slug'] ?? ''));
            if (!$post) {
                $item['status'] = 'failed';
                $item['sent_at'] = date('Y-m-d H:i:s', $now);
                $item['error'] = 'Artículo no encontrado.';
                $result['failed']++;
                continue;
            }

            $prefix = (string)($rulesById[$item['rule_id'] ?? '']['custom_prefix'] ?? '');
            $sendRes = fr_send_post($post, $prefix);
            $item['sent_at'] = date('Y-m-d H:i:s', $now);
            if (!empty($sendRes['ok'])) {
                $item['status'] = 'sent';
                $item['toot_url'] = (string)($sendRes['url'] ?? '');
                $item['error'] = '';
                $result['sent']++;
            } else {
                $item['status'] = 'failed';
                $item['error'] = (string)($sendRes['error'] ?? 'Error desconocido');
                $result['failed']++;
            }
        }
        unset($item);

        if ($changed) {
            fr_save_data($data);
        }
    } finally {
        @flock($lockFp, LOCK_UN);
        @fclose($lockFp);
    }

    return $result;
}

/**
 * Pseudo-cron ligero en peticiones web públicas (máx. 1 vez cada 55 segundos).
 */
if (PHP_SAPI !== 'cli') {
    $uri = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH) ?: '/';
    $isAdminOrApi = false;
    foreach (['/admin', '/install', '/api'] as $prefix) {
        if ($uri === $prefix || str_starts_with($uri, $prefix . '/')) {
            $isAdminOrApi = true;
            break;
        }
    }
    if (!$isAdminOrApi) {
        register_shutdown_function(static function (): void {
            $lastFile = fr_last_run_file();
            $lastRun = is_file($lastFile) ? (int)@file_get_contents($lastFile) : 0;
            if ((time() - $lastRun) < 55) {
                return;
            }
            @file_put_contents($lastFile, (string)time(), LOCK_EX);
            if (function_exists('fastcgi_finish_request')) {
                @fastcgi_finish_request();
            }
            fr_run_due_queue(3);
        });
    }
}
