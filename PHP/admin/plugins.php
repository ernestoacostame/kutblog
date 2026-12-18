<?php
require_once dirname(__DIR__) . '/core/config.php';
require_once dirname(__DIR__) . '/core/auth.php';
require_once dirname(__DIR__) . '/core/theme.php';
require_once __DIR__ . '/layout.php';
require_login();
require_permission('manage_plugins');

$pluginsDir = dirname(__DIR__) . '/plugins';
if (!is_dir($pluginsDir)) {
    @mkdir($pluginsDir, 0755, true);
}

// Helper to get available plugins
function get_available_plugins(): array {
    global $pluginsDir;
    if (!is_dir($pluginsDir)) return [];

    $plugins = [];
    $folders = array_diff(scandir($pluginsDir), ['.', '..']);
    foreach ($folders as $folder) {
        $path = "$pluginsDir/$folder";
        if (is_dir($path) && file_exists("$path/plugin.json")) {
            $meta = json_decode(file_get_contents("$path/plugin.json"), true);
            if ($meta && isset($meta['id'])) {
                $meta['folder'] = $folder;
                $meta['has_options'] = file_exists("$path/opciones.php") || file_exists("$path/options.php");
                $plugins[$meta['id']] = $meta;
            }
        }
    }
    return $plugins;
}

$csrf = generate_csrf();
$msg = '';
$error = '';

function plugin_upload_clean_path(string $raw): ?string {
    if (strpos($raw, "\0") !== false) {
        return null;
    }
    $raw = str_replace('\\', '/', $raw);
    $raw = ltrim($raw, '/');
    $parts = [];
    foreach (explode('/', $raw) as $part) {
        if ($part === '' || $part === '.') {
            continue;
        }
        if ($part === '..') {
            return null;
        }
        $parts[] = $part;
    }
    return implode('/', $parts);
}

function plugin_upload_detect_prefix(array $paths): ?string {
    $candidates = [];
    foreach ($paths as $p) {
        if ($p === 'plugin.json') {
            return '';
        }
        if (substr($p, -12) === '/plugin.json') {
            $dir = substr($p, 0, -11); // includes trailing '/'
            if (substr_count($dir, '/') === 1) {
                $candidates[] = $dir;
            }
        }
    }
    return $candidates[0] ?? null;
}

function plugin_upload_validate_meta(string $jsonRaw): ?array {
    $meta = json_decode($jsonRaw, true);
    if (!is_array($meta)) {
        return null;
    }
    $id = trim((string)($meta['id'] ?? ''));
    if ($id === '' || !preg_match('/^[a-z0-9_-]{1,64}$/i', $id)) {
        return null;
    }
    $meta['id'] = $id;
    return $meta;
}

function plugin_upload_write_files(string $targetDir, array $filesMap): void {
    if (!is_dir($targetDir)) {
        mkdir($targetDir, 0755, true);
    }
    foreach ($filesMap as $rel => $content) {
        $dest = $targetDir . '/' . $rel;
        $parent = dirname($dest);
        if (!is_dir($parent)) {
            mkdir($parent, 0755, true);
        }
        file_put_contents($dest, $content);
        @chmod($dest, 0644);
    }
}

function plugin_upload_rrmdir(string $dir): void {
    if (!is_dir($dir)) {
        return;
    }
    $items = @scandir($dir);
    if (!is_array($items)) {
        return;
    }
    foreach ($items as $item) {
        if ($item === '.' || $item === '..') {
            continue;
        }
        $path = $dir . '/' . $item;
        if (is_link($path) || !is_dir($path)) {
            @unlink($path);
        } else {
            plugin_upload_rrmdir($path);
        }
    }
    @rmdir($dir);
}

function plugin_upload_collect_dir(string $dir): ?array {
    $entries = [];
    $baseLen = strlen(rtrim($dir, '/')) + 1;
    $it = new RecursiveIteratorIterator(
        new RecursiveDirectoryIterator($dir, FilesystemIterator::SKIP_DOTS),
        RecursiveIteratorIterator::SELF_FIRST
    );
    foreach ($it as $item) {
        if ($item->isLink()) {
            return null;
        }
        if ($item->isDir()) {
            continue;
        }
        $relRaw = substr($item->getPathname(), $baseLen);
        $clean = plugin_upload_clean_path($relRaw);
        if ($clean === null) {
            return null;
        }
        if ($clean === '' || strpos($clean, '__MACOSX/') === 0 || basename($clean) === '.DS_Store') {
            continue;
        }
        $entries[$clean] = $item->getPathname();
    }
    return $entries;
}

function plugin_upload_install_from_map(array $rawEntries, string $pluginsDir, string $notFoundMsg): array {
    if (empty($rawEntries)) {
        return ['', 'El paquete o carpeta no contiene archivos válidos.'];
    }
    $prefix = plugin_upload_detect_prefix(array_keys($rawEntries));
    if ($prefix === null) {
        return ['', $notFoundMsg];
    }
    $metaContent = @file_get_contents($rawEntries[$prefix . 'plugin.json']);
    $meta = is_string($metaContent) ? plugin_upload_validate_meta($metaContent) : null;
    if (!$meta) {
        return ['', 'El archivo plugin.json no es válido o le falta un "id" alfanumérico.'];
    }
    $filesMap = [];
    foreach ($rawEntries as $clean => $srcPath) {
        if ($prefix !== '' && strpos($clean, $prefix) !== 0) {
            continue;
        }
        $rel = $prefix === '' ? $clean : substr($clean, strlen($prefix));
        if ($rel === '') {
            continue;
        }
        $content = @file_get_contents($srcPath);
        if ($content !== false) {
            $filesMap[$rel] = $content;
        }
    }
    $targetDir = $pluginsDir . '/' . $meta['id'];
    $existed = is_dir($targetDir);
    plugin_upload_write_files($targetDir, $filesMap);
    $msg = ($existed ? 'Plugin actualizado' : 'Plugin instalado') . ' correctamente: ' . ($meta['name'] ?? $meta['id']) . ' (' . count($filesMap) . ' archivos).';
    return [$msg, ''];
}

function plugin_upload_find_bin(array $candidates): ?string {
    if (!function_exists('exec')) {
        return null;
    }
    foreach ($candidates as $bin) {
        $out = [];
        $code = 1;
        @exec('command -v ' . escapeshellarg($bin) . ' 2>/dev/null', $out, $code);
        if ($code === 0 && !empty($out[0])) {
            return trim($out[0]);
        }
    }
    return null;
}

function plugin_upload_detect_ext(string $filename): string {
    $lower = strtolower(basename($filename));
    foreach (['.tar.gz', '.tar.bz2', '.tar.xz'] as $compound) {
        if (substr($lower, -strlen($compound)) === $compound) {
            return ltrim($compound, '.');
        }
    }
    return strtolower(pathinfo($lower, PATHINFO_EXTENSION));
}

function plugin_upload_extract_archive(string $tmpFile, string $origName, string $extractDir): ?string {
    $ext = plugin_upload_detect_ext($origName);
    $allowed = ['zip', 'tar', 'tar.gz', 'tgz', 'tar.bz2', 'tbz2', 'tar.xz', 'txz', 'rar', '7z'];
    if (!in_array($ext, $allowed, true)) {
        return 'Formato no soportado. Usa .zip, .tar, .tar.gz, .tgz, .tar.bz2, .tar.xz, .rar o .7z.';
    }

    $archivePath = dirname($extractDir) . '/archive.' . $ext;
    if (!@copy($tmpFile, $archivePath)) {
        return 'No se pudo preparar el archivo temporal para extraerlo.';
    }

    if ($ext === 'zip') {
        if (class_exists('ZipArchive')) {
            $zip = new ZipArchive();
            if ($zip->open($archivePath) !== true) {
                return 'El archivo .zip no es válido o está dañado.';
            }
            for ($i = 0; $i < $zip->numFiles; $i++) {
                $stat = $zip->statIndex($i);
                $name = $stat['name'] ?? '';
                if ($name !== '' && plugin_upload_clean_path($name) === null) {
                    $zip->close();
                    return 'El archivo .zip contiene rutas no seguras.';
                }
            }
            $ok = $zip->extractTo($extractDir);
            $zip->close();
            return $ok ? null : 'No se pudo extraer el archivo .zip.';
        }
        $bin = plugin_upload_find_bin(['unzip', 'bsdtar', '7z', '7za']);
        if (!$bin) {
            return 'Ni ZipArchive ni unzip/7z están disponibles en este servidor.';
        }
        $b = basename($bin);
        if ($b === 'unzip') {
            $cmd = escapeshellarg($bin) . ' -qq -o ' . escapeshellarg($archivePath) . ' -d ' . escapeshellarg($extractDir);
        } elseif ($b === 'bsdtar') {
            $cmd = escapeshellarg($bin) . ' -xf ' . escapeshellarg($archivePath) . ' -C ' . escapeshellarg($extractDir);
        } else {
            $cmd = escapeshellarg($bin) . ' x -y -o' . escapeshellarg($extractDir) . ' ' . escapeshellarg($archivePath);
        }
        @exec($cmd . ' 2>&1', $out, $code);
        return $code === 0 ? null : 'No se pudo extraer el archivo .zip.';
    }

    if (in_array($ext, ['tar', 'tar.gz', 'tgz', 'tar.bz2', 'tbz2', 'tar.xz', 'txz'], true)) {
        if (in_array($ext, ['tar', 'tar.gz', 'tgz', 'tar.bz2', 'tbz2'], true) && class_exists('PharData')) {
            try {
                $phar = new PharData($archivePath);
                $phar->extractTo($extractDir, null, true);
                return null;
            } catch (Throwable $e) {
                // Fallback to system tar below
            }
        }
        $bin = plugin_upload_find_bin(['tar', 'bsdtar']);
        if (!$bin) {
            return 'No hay soporte disponible para extraer .' . $ext . ' en este servidor.';
        }
        $cmd = escapeshellarg($bin) . ' --no-same-owner -xf ' . escapeshellarg($archivePath) . ' -C ' . escapeshellarg($extractDir);
        @exec($cmd . ' 2>&1', $out, $code);
        return $code === 0 ? null : 'No se pudo extraer el archivo .' . $ext . '.';
    }

    if ($ext === 'rar') {
        $bin = plugin_upload_find_bin(['unrar', 'unar', 'bsdtar', '7z', '7za']);
        if (!$bin) {
            return 'No se encontró un extractor compatible para .rar (instala unrar, unar, bsdtar o 7z en el servidor).';
        }
        $b = basename($bin);
        if ($b === 'unrar') {
            $cmd = escapeshellarg($bin) . ' x -o+ -inul ' . escapeshellarg($archivePath) . ' ' . escapeshellarg($extractDir . '/');
        } elseif ($b === 'unar') {
            $cmd = escapeshellarg($bin) . ' -q -f -o ' . escapeshellarg($extractDir) . ' ' . escapeshellarg($archivePath);
        } elseif ($b === 'bsdtar') {
            $cmd = escapeshellarg($bin) . ' -xf ' . escapeshellarg($archivePath) . ' -C ' . escapeshellarg($extractDir);
        } else {
            $cmd = escapeshellarg($bin) . ' x -y -o' . escapeshellarg($extractDir) . ' ' . escapeshellarg($archivePath);
        }
        @exec($cmd . ' 2>&1', $out, $code);
        return $code === 0 ? null : 'No se pudo extraer el archivo .rar (verifica que no esté dañado o protegido con contraseña).';
    }

    if ($ext === '7z') {
        $bin = plugin_upload_find_bin(['7z', '7za', 'unar', 'bsdtar']);
        if (!$bin) {
            return 'No se encontró un extractor compatible para .7z (instala p7zip/7z, unar o bsdtar en el servidor).';
        }
        $b = basename($bin);
        if ($b === 'unar') {
            $cmd = escapeshellarg($bin) . ' -q -f -o ' . escapeshellarg($extractDir) . ' ' . escapeshellarg($archivePath);
        } elseif ($b === 'bsdtar') {
            $cmd = escapeshellarg($bin) . ' -xf ' . escapeshellarg($archivePath) . ' -C ' . escapeshellarg($extractDir);
        } else {
            $cmd = escapeshellarg($bin) . ' x -y -o' . escapeshellarg($extractDir) . ' ' . escapeshellarg($archivePath);
        }
        @exec($cmd . ' 2>&1', $out, $code);
        return $code === 0 ? null : 'No se pudo extraer el archivo .7z.';
    }

    return 'Formato de archivo no soportado.';
}

// Handle activation/deactivation and plugin uploads
if ($_SERVER['REQUEST_METHOD'] === 'POST') {
    if (!verify_csrf($_POST['csrf'] ?? '')) {
        $error = 'Security error.';
    } else {
        $action = $_POST['action'] ?? '';
        $plugin_id = $_POST['plugin_id'] ?? '';
        $config = cms_config();
        $active = $config['active_plugins'] ?? [];
        $pluginsDir = dirname(__DIR__) . '/plugins';

        if ($action === 'activate') {
            $avail = get_available_plugins();
            if (!isset($avail[$plugin_id])) {
                $error = 'Plugin no válido.';
            } elseif (!in_array($plugin_id, $active, true)) {
                $active[] = $plugin_id;
                $config['active_plugins'] = array_values($active);
                cms_save_config($config);
                $msg = 'Plugin activado correctamente.';
            }
        } elseif ($action === 'deactivate') {
            $active = array_values(array_diff($active, [$plugin_id]));
            $config['active_plugins'] = $active;
            cms_save_config($config);
            $msg = 'Plugin desactivado correctamente.';
        } elseif ($action === 'upload_archive') {
            $uploaded = $_FILES['plugin_archive'] ?? null;
            if (!$uploaded || ($uploaded['error'] ?? UPLOAD_ERR_NO_FILE) !== UPLOAD_ERR_OK) {
                $error = 'Error al subir el paquete del plugin.';
            } else {
                $tmpBase = rtrim(sys_get_temp_dir(), '/') . '/kutblog_plugin_' . bin2hex(random_bytes(8));
                $extractDir = $tmpBase . '/extracted';
                @mkdir($extractDir, 0755, true);
                try {
                    $extractErr = plugin_upload_extract_archive($uploaded['tmp_name'], (string)($uploaded['name'] ?? ''), $extractDir);
                    if ($extractErr !== null) {
                        $error = $extractErr;
                    } else {
                        $rawEntries = plugin_upload_collect_dir($extractDir);
                        if ($rawEntries === null) {
                            $error = 'El paquete contiene enlaces simbólicos o rutas no seguras.';
                        } else {
                            [$msg, $error] = plugin_upload_install_from_map(
                                $rawEntries,
                                $pluginsDir,
                                'No se encontró un archivo plugin.json válido en la raíz o carpeta principal del paquete.'
                            );
                        }
                    }
                } finally {
                    plugin_upload_rrmdir($tmpBase);
                }
            }
        } elseif ($action === 'upload_folder') {
            $uploaded = $_FILES['plugin_folder'] ?? null;
            if (!$uploaded || empty($uploaded['name']) || !is_array($uploaded['name'])) {
                $error = 'No se recibieron archivos de la carpeta seleccionada.';
            } else {
                $rawEntries = [];
                $traversalError = false;
                $count = count($uploaded['name']);
                for ($i = 0; $i < $count; $i++) {
                    if (($uploaded['error'][$i] ?? UPLOAD_ERR_NO_FILE) !== UPLOAD_ERR_OK) {
                        continue;
                    }
                    $rawPath = $uploaded['full_path'][$i] ?? $uploaded['name'][$i] ?? '';
                    $clean = plugin_upload_clean_path((string)$rawPath);
                    if ($clean === null) {
                        $traversalError = true;
                        break;
                    }
                    if ($clean === '' || strpos($clean, '__MACOSX/') === 0 || basename($clean) === '.DS_Store') {
                        continue;
                    }
                    $rawEntries[$clean] = $uploaded['tmp_name'][$i];
                }

                if ($traversalError) {
                    $error = 'La carpeta contiene rutas no seguras.';
                } else {
                    [$msg, $error] = plugin_upload_install_from_map(
                        $rawEntries,
                        $pluginsDir,
                        'No se encontró un archivo plugin.json válido dentro de la carpeta subida.'
                    );
                }
            }
        }
    }
}

$available_plugins = get_available_plugins();
$config = cms_config();
$active_plugins = $config['active_plugins'] ?? [];

$sub_action = $_GET['action'] ?? '';
$pluginId = $_GET['plugin'] ?? '';

// Router for plugin settings
if ($sub_action === 'settings' && $pluginId !== '') {
    if (!isset($available_plugins[$pluginId])) {
        header('Location: ' . base_url() . '/admin/plugins.php');
        exit;
    }
    if (!in_array($pluginId, $active_plugins)) {
        header('Location: ' . base_url() . '/admin/plugins.php?error=inactive');
        exit;
    }

    $plugin = $available_plugins[$pluginId];
    $folder = $plugin['folder'];
    $optionsFile = "$pluginsDir/$folder/opciones.php";
    if (!file_exists($optionsFile)) {
        $optionsFile = "$pluginsDir/$folder/options.php";
    }

    if (file_exists($optionsFile)) {
        // Load layout header for configuration view
        $active_nav = ($pluginId === 'wp-import') ? 'import' : (($pluginId === 'search-replace') ? 'tools' : (($pluginId === 'series') ? 'series' : 'plugins'));
        $page_header_title = ($pluginId === 'wp-import' || $pluginId === 'search-replace') ? htmlspecialchars($plugin['name']) : ('Configurar ' . htmlspecialchars($plugin['name']));
        admin_header($page_header_title, $active_nav);
        ?>
        </div>
      </div>
      <div class="page-body">
        <?php
        require $optionsFile;
        ?>
      </div>
      </body>
      </html>
        <?php
        exit;
    } else {
        header('Location: ' . base_url() . '/admin/plugins.php');
        exit;
    }
}

admin_header('Plugins', 'plugins');
?>
    </div>
  </div>
  <div class="page-body">
    <?php if ($msg): ?><div class="alert alert-success">✓ <?= htmlspecialchars($msg) ?></div><?php endif; ?>
    <?php if ($error || (($_GET['error'] ?? '') === 'inactive')): ?>
        <div class="alert alert-error">⚠ <?= htmlspecialchars($error ?: 'El plugin debe estar activo para configurarlo.') ?></div>
    <?php endif; ?>

    <div class="card" style="margin-bottom:2rem">
      <div class="card-header">
        <span class="card-title">Instalar / Subir plugin</span>
      </div>
      <div style="padding:1.25rem;display:grid;grid-template-columns:repeat(auto-fit,minmax(280px,1fr));gap:1.25rem">
        <form method="post" enctype="multipart/form-data" style="border:1px solid var(--border);border-radius:var(--radius-sm);padding:1rem;background:var(--surface2)">
          <input type="hidden" name="csrf" value="<?= $csrf ?>">
          <input type="hidden" name="action" value="upload_archive">
          <div style="font-weight:600;margin-bottom:.35rem">Subir paquete comprimido</div>
          <p class="form-hint" style="margin-bottom:.75rem">Soporta <code>.zip</code>, <code>.tar</code>, <code>.tar.gz</code>, <code>.tgz</code>, <code>.tar.bz2</code>, <code>.tar.xz</code>, <code>.rar</code> y <code>.7z</code> con <code>plugin.json</code>.</p>
          <div style="display:flex;gap:.5rem;align-items:center;flex-wrap:wrap">
            <input type="file" name="plugin_archive" accept=".zip,.tar,.gz,.tgz,.bz2,.tbz2,.xz,.txz,.rar,.7z,application/zip,application/x-tar,application/gzip,application/x-rar-compressed,application/x-7z-compressed" required style="flex:1;min-width:0;font-size:.85rem">
            <button type="submit" class="btn btn-primary btn-sm">Subir paquete</button>
          </div>
        </form>

        <form method="post" enctype="multipart/form-data" style="border:1px solid var(--border);border-radius:var(--radius-sm);padding:1rem;background:var(--surface2)">
          <input type="hidden" name="csrf" value="<?= $csrf ?>">
          <input type="hidden" name="action" value="upload_folder">
          <div style="font-weight:600;margin-bottom:.35rem">Subir carpeta de plugin</div>
          <p class="form-hint" style="margin-bottom:.75rem">Selecciona la carpeta completa del plugin que contiene <code>plugin.json</code> y sus archivos.</p>
          <div style="display:flex;gap:.5rem;align-items:center;flex-wrap:wrap">
            <input type="file" name="plugin_folder[]" webkitdirectory directory multiple required style="flex:1;min-width:0;font-size:.85rem">
            <button type="submit" class="btn btn-primary btn-sm">Subir carpeta</button>
          </div>
        </form>
      </div>
    </div>

    <div class="card" style="margin-bottom:2rem">
      <div class="card-header">
        <span class="card-title">Plugins instalados</span>
      </div>
      <div class="card-body" style="padding:0">
        <?php if (empty($available_plugins)): ?>
          <div style="text-align:center; padding:3rem; color:var(--muted)">
            <svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" style="margin-bottom:0.75rem; opacity:0.6"><rect x="3" y="3" width="7" height="7"/><rect x="14" y="3" width="7" height="7"/><rect x="14" y="14" width="7" height="7"/><rect x="3" y="14" width="7" height="7"/></svg>
            <p>No se encontraron plugins instalados en la carpeta `/plugins/`.</p>
          </div>
        <?php else: ?>
          <div style="display:flex; flex-direction:column">
            <?php foreach ($available_plugins as $id => $plugin): 
                $is_active = in_array($id, $active_plugins);
            ?>
              <div style="display:flex; align-items:center; justify-content:space-between; gap:1.5rem; padding:1.25rem 1.5rem; border-bottom:1px solid var(--border); transition:background-color 0.15s">
                <div style="flex:1; min-width:0">
                  <div style="display:flex; align-items:center; gap:0.5rem; flex-wrap:wrap">
                    <span style="font-weight:600; font-size:1rem; color:var(--text)"><?= htmlspecialchars($plugin['name']) ?></span>
                    <span class="badge <?= $is_active ? 'badge-green' : 'badge-gray' ?>" style="font-size:0.7rem">
                      <?= $is_active ? 'Activo' : 'Inactivo' ?>
                    </span>
                  </div>
                  <?php if (!empty($plugin['description'])): ?>
                    <p style="font-size:0.85rem; color:var(--text2); margin:0.35rem 0 0.5rem; line-height:1.4"><?= htmlspecialchars($plugin['description']) ?></p>
                  <?php endif; ?>
                  <div style="display:flex; gap:1rem; font-size:0.75rem; color:var(--muted)">
                    <span>Versión: <strong><?= htmlspecialchars($plugin['version'] ?? '1.0') ?></strong></span>
                    <span>Autor: <strong><?= htmlspecialchars($plugin['author'] ?? 'Desconocido') ?></strong></span>
                  </div>
                </div>
                
                <div style="display:flex; align-items:center; gap:0.5rem; flex-shrink:0">
                  <?php if ($is_active && $plugin['has_options']): ?>
                    <a class="btn btn-secondary btn-sm" href="<?= base_url() ?>/admin/plugins.php?action=settings&plugin=<?= urlencode($id) ?>">
                      Configurar
                    </a>
                  <?php endif; ?>

                  <form method="POST" style="margin:0">
                    <input type="hidden" name="csrf" value="<?= $csrf ?>">
                    <input type="hidden" name="plugin_id" value="<?= htmlspecialchars($id) ?>">
                    <?php if ($is_active): ?>
                      <input type="hidden" name="action" value="deactivate">
                      <button type="submit" class="btn btn-danger btn-sm" style="min-width:90px; justify-content:center">
                        Desactivar
                      </button>
                    <?php else: ?>
                      <input type="hidden" name="action" value="activate">
                      <button type="submit" class="btn btn-primary btn-sm" style="min-width:90px; justify-content:center">
                        Activar
                      </button>
                    <?php endif; ?>
                  </form>
                </div>
              </div>
            <?php endforeach; ?>
          </div>
        <?php endif; ?>
      </div>
    </div>
  </div>
</div>
</body>
</html>
