<?php
/**
 * Pruebas del plugin Umami Analytics.
 *
 * Ejecutar con:
 *   podman run --rm -v "$PWD":/app:z -w /app docker.io/library/php:8.2-cli \
 *     php plugins/umami/tests/run.php
 */

$testTempDir = sys_get_temp_dir() . '/kutblog_umami_test_' . bin2hex(random_bytes(6));
define('ROOT_PATH', $testTempDir);
define('CONTENT_PATH', $testTempDir . '/content');

if (!function_exists('base_url')) {
    function base_url(): string {
        return 'https://ejemplo.com/blog';
    }
}

require_once dirname(__DIR__) . '/umami.php';

$testCount = 0;
$failCount = 0;

function run_test(string $name, callable $callback): void {
    global $testCount, $failCount;
    $testCount++;
    try {
        $callback();
        echo "  [PASS] {$name}\n";
    } catch (Throwable $e) {
        $failCount++;
        echo "  [FAIL] {$name}\n";
        echo "         Error: " . $e->getMessage() . "\n";
    }
}

function clean_test_env(): void {
    $dir = CONTENT_PATH;
    if (!is_dir($dir)) {
        return;
    }
    $rdi = new RecursiveDirectoryIterator($dir, RecursiveDirectoryIterator::SKIP_DOTS);
    $rii = new RecursiveIteratorIterator($rdi, RecursiveIteratorIterator::CHILD_FIRST);
    foreach ($rii as $file) {
        if ($file->isDir()) {
            @rmdir($file->getRealPath());
        } else {
            @unlink($file->getRealPath());
        }
    }
    @rmdir($dir);
}

function assert_true($expr, string $msg = 'Se esperaba verdadero'): void {
    if (!$expr) {
        throw new RuntimeException($msg);
    }
}

function assert_equals($expected, $actual, string $msg = ''): void {
    if ($expected !== $actual) {
        $msg = $msg ?: ('Esperado: ' . var_export($expected, true) . ', obtenido: ' . var_export($actual, true));
        throw new RuntimeException($msg);
    }
}

function assert_contains(string $needle, string $haystack, string $msg = ''): void {
    if (strpos($haystack, $needle) === false) {
        $msg = $msg ?: ("No se encontró «{$needle}» en el resultado.");
        throw new RuntimeException($msg);
    }
}

function assert_not_contains(string $needle, string $haystack, string $msg = ''): void {
    if (strpos($haystack, $needle) !== false) {
        $msg = $msg ?: ("Se encontró «{$needle}» y no debería estar.");
        throw new RuntimeException($msg);
    }
}

echo "========================================================\n";
echo "PRUEBAS DEL PLUGIN UMAMI ANALYTICS\n";
echo "========================================================\n\n";

run_test('1. Sin configuración no se genera ningún script', function () {
    clean_test_env();
    $config = umami_config();
    assert_equals(true, $config['enabled']);
    assert_equals('', $config['script_url']);
    assert_equals('', $config['website_id']);
    assert_equals('', umami_script_tag());
});

run_test('2. Normalización y validación de la URL', function () {
    assert_equals('https://umami.example.com/script.js', umami_normalize_script_url('umami.example.com/script.js'));
    assert_equals('http://localhost:3000/script.js', umami_normalize_script_url('http://localhost:3000/script.js'));
    assert_true(umami_is_valid_script_url('https://umami.example.com/script.js'));
    assert_true(!umami_is_valid_script_url('javascript:alert(1)'));
    assert_true(!umami_is_valid_script_url('ftp://umami.example.com/script.js'));
    assert_true(!umami_is_valid_script_url(''));
});

run_test('3. Validación del Website ID', function () {
    assert_true(umami_is_valid_website_id('12345678-1234-1234-1234-123456789abc'));
    assert_true(umami_is_valid_website_id('sitio_principal-1'));
    assert_true(!umami_is_valid_website_id(''));
    assert_true(!umami_is_valid_website_id('<script>alert(1)</script>'));
    assert_true(!umami_is_valid_website_id('id con espacios'));
});

run_test('4. Guardado y lectura de la configuración', function () {
    clean_test_env();
    $saved = umami_save_config([
        'enabled'    => true,
        'script_url' => 'https://umami.example.com/script.js',
        'website_id' => '12345678-1234-1234-1234-123456789abc',
    ]);
    assert_true($saved, 'La configuración debería guardarse.');
    assert_true(is_file(umami_config_file()), 'Debería existir content/umami.json.');

    $config = umami_config();
    assert_equals(true, $config['enabled']);
    assert_equals('https://umami.example.com/script.js', $config['script_url']);
    assert_equals('12345678-1234-1234-1234-123456789abc', $config['website_id']);

    $tag = umami_script_tag();
    assert_contains('defer', $tag);
    assert_contains('src="https://umami.example.com/script.js"', $tag);
    assert_contains('data-website-id="12345678-1234-1234-1234-123456789abc"', $tag);
});

run_test('5. Inserción antes de </head> una sola vez', function () {
    $html = '<!DOCTYPE html><html><head><title>Prueba</title></head><body>Hola</body></html>';
    $result = umami_inject($html);
    assert_contains('data-website-id=', $result);
    assert_equals(1, substr_count($result, '<script defer'));
    assert_true(strpos($result, '<script defer') < strpos($result, '</head>'), 'El script debe quedar antes de </head>.');
});

run_test('6. No duplica el script si ya existe Umami', function () {
    $html = '<html><head><script defer src="https://umami.example.com/script.js" data-website-id="otro"></script></head><body></body></html>';
    assert_equals($html, umami_inject($html));
});

run_test('7. No modifica respuestas que no son HTML', function () {
    $xml = '<?xml version="1.0"?><rss version="2.0"><channel><title>Blog</title></channel></rss>';
    assert_equals($xml, umami_inject($xml));
});

run_test('8. Desactivar el seguimiento detiene la inserción', function () {
    umami_save_config([
        'enabled'    => false,
        'script_url' => 'https://umami.example.com/script.js',
        'website_id' => '12345678-1234-1234-1234-123456789abc',
    ]);
    assert_equals('', umami_script_tag());
    $html = '<html><head><title>Prueba</title></head><body></body></html>';
    assert_equals($html, umami_inject($html));
});

run_test('9. El booleano se guarda como booleano real', function () {
    umami_save_config([
        'enabled'    => '1',
        'script_url' => 'https://umami.example.com/script.js',
        'website_id' => '12345678-1234-1234-1234-123456789abc',
    ]);
    $raw = json_decode((string) file_get_contents(umami_config_file()), true);
    assert_equals(true, $raw['enabled']);
});

run_test('10. Se excluyen panel, instalador y APIs', function () {
    $_SERVER['REQUEST_URI'] = '/blog/admin/plugins.php';
    assert_true(umami_is_excluded_request());
    $_SERVER['REQUEST_URI'] = '/blog/install/';
    assert_true(umami_is_excluded_request());
    $_SERVER['REQUEST_URI'] = '/blog/api/track.php';
    assert_true(umami_is_excluded_request());
    $_SERVER['REQUEST_URI'] = '/blog/articulo/admin-tips';
    assert_true(!umami_is_excluded_request());
    $_SERVER['REQUEST_URI'] = '/blog/';
    assert_true(!umami_is_excluded_request());
});

run_test('11. La ruta se normaliza en instalaciones con subcarpeta', function () {
    $_SERVER['REQUEST_URI'] = '/blog/articulo/hola?x=1';
    assert_equals('/articulo/hola', umami_request_path());
});

clean_test_env();

echo "\n========================================================\n";
echo "RESULTADO: {$testCount} pruebas, {$failCount} fallidas\n";
echo "========================================================\n";

exit($failCount === 0 ? 0 : 1);
