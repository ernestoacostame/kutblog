<?php
defined('ROOT_PATH') || exit;

function fa_config_file(): string {
    return CONTENT_PATH . '/fediverse_account.json';
}

function fa_default_config(): array {
    return [
        'instance_url' => '',
        'access_token' => '',
        'visibility'   => 'public',
        'auto_publish' => true,
        'account_acct' => '',
    ];
}

function fa_config(): array {
    $defaults = fa_default_config();
    $file = fa_config_file();
    if (!is_file($file)) return $defaults;
    $data = json_decode((string)@file_get_contents($file), true);
    return is_array($data) ? array_merge($defaults, $data) : $defaults;
}

function fa_save_config(array $data): bool {
    $dir = dirname(fa_config_file());
    if (!is_dir($dir)) @mkdir($dir, 0755, true);
    $instance = rtrim(trim((string)($data['instance_url'] ?? '')), '/');
    if ($instance !== '' && !preg_match('#^https?://#i', $instance)) {
        $instance = 'https://' . ltrim($instance, '/');
    }
    $vis = in_array($data['visibility'] ?? '', ['public', 'unlisted', 'private'], true) ? $data['visibility'] : 'public';
    $payload = json_encode([
        'instance_url' => $instance,
        'access_token' => trim((string)($data['access_token'] ?? '')),
        'visibility'   => $vis,
        'auto_publish' => !empty($data['auto_publish']),
        'account_acct' => trim((string)($data['account_acct'] ?? '')),
    ], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
    return $payload !== false && @file_put_contents(fa_config_file(), $payload . "\n", LOCK_EX) !== false;
}

function fa_http_request(string $url, string $method = 'GET', array $headers = [], mixed $body = null): array {
    if (!function_exists('curl_init')) {
        return ['code' => 0, 'body' => '', 'error' => 'cURL no disponible'];
    }
    $ch = curl_init($url);
    $opts = [
        CURLOPT_RETURNTRANSFER => true,
        CURLOPT_FOLLOWLOCATION => true,
        CURLOPT_MAXREDIRS      => 3,
        CURLOPT_CONNECTTIMEOUT => 6,
        CURLOPT_TIMEOUT        => 20,
        CURLOPT_USERAGENT      => 'KutBlog/' . (defined('APP_VERSION') ? APP_VERSION : '2.3'),
    ];
    if ($method !== 'GET') {
        $opts[CURLOPT_CUSTOMREQUEST] = $method;
    }
    if ($body !== null) {
        $opts[CURLOPT_POSTFIELDS] = $body;
    }
    if (!empty($headers)) {
        $opts[CURLOPT_HTTPHEADER] = $headers;
    }
    curl_setopt_array($ch, $opts);
    $resp = curl_exec($ch);
    $code = (int)curl_getinfo($ch, CURLINFO_HTTP_CODE);
    $err  = curl_error($ch);
    unset($ch);
    return ['code' => $code, 'body' => (string)$resp, 'error' => $err];
}

function fa_verify_credentials(?string $instanceUrl = null, ?string $token = null): array {
    $cfg = fa_config();
    $inst = rtrim(trim($instanceUrl ?? $cfg['instance_url']), '/');
    $tok  = trim($token ?? $cfg['access_token']);
    if ($inst === '' || $tok === '') {
        return ['ok' => false, 'error' => 'Falta la URL de la instancia o el Access Token.'];
    }
    $res = fa_http_request($inst . '/api/v1/accounts/verify_credentials', 'GET', [
        'Authorization: Bearer ' . $tok,
        'Accept: application/json',
    ]);
    $json = json_decode($res['body'], true);
    if ($res['code'] >= 200 && $res['code'] < 300 && !empty($json['username'])) {
        $host = parse_url($inst, PHP_URL_HOST) ?: '';
        $acct = '@' . $json['username'] . ($host ? '@' . $host : '');
        return ['ok' => true, 'acct' => $acct, 'display_name' => $json['display_name'] ?? $json['username']];
    }
    return ['ok' => false, 'error' => $json['error'] ?? ('HTTP ' . $res['code'] . ' ' . $res['error'])];
}

function fa_upload_featured_image(string $inst, string $tok, string $imageUrl, string $altText = ''): ?string {
    $imageUrl = trim($imageUrl);
    if ($imageUrl === '') return null;

    $tmpFile = null;
    $mime = 'image/jpeg';
    $filename = 'cover.jpg';

    $pathPart = parse_url($imageUrl, PHP_URL_PATH) ?: $imageUrl;
    $localCandidate = ROOT_PATH . '/' . ltrim($pathPart, '/');
    if (is_file($localCandidate) && is_readable($localCandidate)) {
        $tmpFile = $localCandidate;
        $filename = basename($localCandidate);
        if (function_exists('mime_content_type')) {
            $mime = @mime_content_type($localCandidate) ?: $mime;
        }
        $deleteAfter = false;
    } elseif (preg_match('#^https?://#i', $imageUrl)) {
        $dl = fa_http_request($imageUrl, 'GET');
        if ($dl['code'] !== 200 || $dl['body'] === '') return null;
        $tmp = @tempnam(sys_get_temp_dir(), 'fa_img_');
        if (!$tmp) return null;
        @file_put_contents($tmp, $dl['body']);
        $tmpFile = $tmp;
        $filename = basename($pathPart) ?: 'cover.jpg';
        if (function_exists('mime_content_type')) {
            $mime = @mime_content_type($tmp) ?: $mime;
        }
        $deleteAfter = true;
    } else {
        return null;
    }

    $fields = [
        'file' => new \CURLFile($tmpFile, $mime, $filename),
    ];
    if ($altText !== '') {
        $fields['description'] = mb_substr($altText, 0, 1500);
    }

    $res = fa_http_request($inst . '/api/v2/media', 'POST', [
        'Authorization: Bearer ' . $tok,
    ], $fields);

    if (!empty($deleteAfter) && $tmpFile) {
        @unlink($tmpFile);
    }

    $json = json_decode($res['body'], true);
    return ($res['code'] >= 200 && $res['code'] < 300 && !empty($json['id'])) ? (string)$json['id'] : null;
}

function fa_build_status_text(array $post): string {
    $plain = static fn(string $s): string => trim((string)preg_replace('/\s+/u', ' ', html_entity_decode(strip_tags($s), ENT_QUOTES | ENT_HTML5, 'UTF-8')));
    $title   = $plain((string)($post['title'] ?? ''));
    $excerpt = $plain((string)($post['excerpt'] ?? ''));
    $link    = rtrim((string)base_url(), '/') . '/article/' . rawurlencode((string)($post['slug'] ?? ''));

    $body = $title;
    if ($excerpt !== '' && $excerpt !== $title) {
        $body .= "\n\n" . $excerpt;
    }
    if (mb_strlen($body) > 440) {
        $body = rtrim(mb_substr($body, 0, 439)) . '…';
    }
    return trim($body) . "\n\n" . $link;
}

function fa_publish_article(array $post, bool $force = false): array {
    if (cms_plugin_is_active('fediverse')) {
        return ['ok' => false, 'error' => 'Fediverso (Instancia) está activo'];
    }
    if (($post['status'] ?? '') !== 'published') {
        return ['ok' => false, 'error' => 'El artículo no está publicado'];
    }
    if (!$force && !empty($post['mastodon_url'])) {
        return ['ok' => true, 'url' => $post['mastodon_url'], 'skipped' => true];
    }

    $cfg  = fa_config();
    $inst = rtrim((string)$cfg['instance_url'], '/');
    $tok  = trim((string)$cfg['access_token']);
    if ($inst === '' || $tok === '') {
        return ['ok' => false, 'error' => 'Configura la instancia y el token en Plugins → Fediverso (Cuenta).'];
    }

    $payload = [
        'status'     => fa_build_status_text($post),
        'visibility' => $cfg['visibility'] ?? 'public',
    ];

    if (!empty($post['featured_image'])) {
        $mediaId = fa_upload_featured_image($inst, $tok, (string)$post['featured_image'], (string)($post['title'] ?? ''));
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

function fa_extract_status_id(string $mastodonUrl): ?string {
    $path = parse_url(trim($mastodonUrl), PHP_URL_PATH) ?: '';
    if ($path === '') return null;
    if (preg_match('#/@[^/]+/([A-Za-z0-9]+)$#', $path, $m)) return $m[1];
    if (preg_match('#/(?:statuses|notice|objects)/([A-Za-z0-9]+)$#', $path, $m)) return $m[1];
    if (preg_match('#/(\d+)$#', $path, $m)) return $m[1];
    return null;
}

function fa_delete_status(string $mastodonUrl): array {
    if (cms_plugin_is_active('fediverse')) {
        return ['ok' => false, 'error' => 'Fediverso (Instancia) está activo'];
    }
    $cfg  = fa_config();
    $inst = rtrim((string)$cfg['instance_url'], '/');
    $tok  = trim((string)$cfg['access_token']);
    if ($inst === '' || $tok === '') {
        return ['ok' => false, 'error' => 'Configura la instancia y el token en Plugins → Fediverso (Cuenta).'];
    }
    $statusId = fa_extract_status_id($mastodonUrl);
    if (!$statusId) {
        return ['ok' => false, 'error' => 'No se pudo extraer el ID del toot desde la URL.'];
    }
    $res = fa_http_request($inst . '/api/v1/statuses/' . rawurlencode($statusId), 'DELETE', [
        'Authorization: Bearer ' . $tok,
        'Accept: application/json',
    ]);
    if (($res['code'] >= 200 && $res['code'] < 300) || $res['code'] === 404) {
        return ['ok' => true];
    }
    $json = json_decode($res['body'], true);
    return ['ok' => false, 'error' => $json['error'] ?? ('HTTP ' . $res['code'] . ($res['error'] ? ' ' . $res['error'] : ''))];
}
