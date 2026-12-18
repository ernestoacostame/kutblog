<?php
/**
 * Plugin: Umami Analytics para KutBlog
 *
 * Inyecta el script de seguimiento de Umami en el <head> de las páginas
 * públicas cuando el plugin está activo y configurado.
 */

if (!defined('ROOT_PATH')) {
    define('ROOT_PATH', dirname(__DIR__, 2));
}
if (!defined('CONTENT_PATH')) {
    define('CONTENT_PATH', ROOT_PATH . '/content');
}

function umami_config_file(): string {
    return CONTENT_PATH . '/umami.json';
}

function umami_default_config(): array {
    return [
        'enabled'    => true,
        'script_url' => '',
        'website_id' => '',
    ];
}

function umami_config(): array {
    $defaults = umami_default_config();
    $file = umami_config_file();
    if (!is_file($file)) {
        return $defaults;
    }

    $raw = @file_get_contents($file);
    if ($raw === false || trim($raw) === '') {
        return $defaults;
    }

    $data = json_decode($raw, true);
    if (!is_array($data)) {
        return $defaults;
    }

    return array_merge($defaults, $data);
}

function umami_save_config(array $data): bool {
    $dir = dirname(umami_config_file());
    if (!is_dir($dir) && !@mkdir($dir, 0755, true)) {
        return false;
    }

    $payload = json_encode([
        'enabled'    => !empty($data['enabled']),
        'script_url' => trim((string) ($data['script_url'] ?? '')),
        'website_id' => trim((string) ($data['website_id'] ?? '')),
    ], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);

    if ($payload === false) {
        return false;
    }

    return @file_put_contents(umami_config_file(), $payload . "\n", LOCK_EX) !== false;
}

function umami_normalize_script_url(string $url): string {
    $url = trim($url);
    if ($url === '') {
        return '';
    }
    if (!preg_match('#^https?://#i', $url)) {
        $url = 'https://' . ltrim($url, '/');
    }
    return $url;
}

function umami_is_valid_script_url(string $url): bool {
    if ($url === '' || !filter_var($url, FILTER_VALIDATE_URL)) {
        return false;
    }
    $scheme = strtolower((string) parse_url($url, PHP_URL_SCHEME));
    return in_array($scheme, ['http', 'https'], true);
}

function umami_is_valid_website_id(string $id): bool {
    return $id !== ''
        && strlen($id) <= 64
        && preg_match('/^[A-Za-z0-9_-]+$/', $id) === 1;
}

/**
 * Construye la etiqueta <script> a partir de un array de configuración.
 */
function umami_build_script_tag(array $config): string {
    if (empty($config['enabled'])) {
        return '';
    }

    $url = trim((string) ($config['script_url'] ?? ''));
    $id  = trim((string) ($config['website_id'] ?? ''));

    if (!umami_is_valid_script_url($url) || !umami_is_valid_website_id($id)) {
        return '';
    }

    return '<script defer src="' . htmlspecialchars($url, ENT_QUOTES, 'UTF-8')
        . '" data-website-id="' . htmlspecialchars($id, ENT_QUOTES, 'UTF-8') . '"></script>';
}

/**
 * Devuelve la etiqueta <script> de Umami o una cadena vacía si el plugin
 * está desactivado, incompleto o mal configurado.
 */
function umami_script_tag(): string {
    return umami_build_script_tag(umami_config());
}

/**
 * Ruta pública normalizada, teniendo en cuenta instalaciones en subcarpetas.
 */
function umami_request_path(): string {
    $uri = parse_url($_SERVER['REQUEST_URI'] ?? '/', PHP_URL_PATH) ?? '/';
    $base = function_exists('base_url') ? (string) base_url() : '';
    $basePath = $base !== '' ? (parse_url($base, PHP_URL_PATH) ?? '') : '';

    if ($basePath && $basePath !== '/' && str_starts_with($uri, $basePath)) {
        $uri = substr($uri, strlen($basePath));
    }

    return '/' . ltrim($uri, '/');
}

/**
 * Evita cargar Umami en el panel, el instalador y las APIs internas.
 */
function umami_is_excluded_request(): bool {
    $path = umami_request_path();
    foreach (['/admin', '/install', '/api'] as $prefix) {
        if ($path === $prefix || str_starts_with($path, $prefix . '/')) {
            return true;
        }
    }
    return false;
}

/**
 * Inserta el script una sola vez antes de </head>.
 */
function umami_inject(string $buffer): string {
    if ($buffer === '' || stripos($buffer, '</head>') === false) {
        return $buffer;
    }
    if (stripos($buffer, 'data-website-id') !== false) {
        return $buffer;
    }

    $tag = umami_script_tag();
    if ($tag === '') {
        return $buffer;
    }

    $result = preg_replace('/<\/head>/i', $tag . "\n</head>", $buffer, 1);
    return is_string($result) ? $result : $buffer;
}

function umami_boot(): void {
    if (PHP_SAPI === 'cli' || !function_exists('cms_is_public_production_request')
        || !cms_is_public_production_request()) {
        return;
    }

    $method = $_SERVER['REQUEST_METHOD'] ?? '';
    if (!in_array($method, ['GET', 'HEAD'], true)) {
        return;
    }
    if (umami_is_excluded_request()) {
        return;
    }

    $config = umami_config();
    if (empty($config['enabled']) || umami_script_tag() === '') {
        return;
    }

    ob_start('umami_inject');
}

umami_boot();
