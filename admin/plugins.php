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
        } elseif ($action === 'upload_zip') {
            if (!class_exists('ZipArchive')) {
                $error = 'La extensión PHP ZipArchive no está disponible en este servidor.';
            } elseif (empty($_FILES['plugin_zip']) || ($_FILES['plugin_zip']['error'] ?? UPLOAD_ERR_NO_FILE) !== UPLOAD_ERR_OK) {
                $error = 'Error al subir el archivo ZIP.';
            } else {
                $tmpZip = $_FILES['plugin_zip']['tmp_name'];
                $zip = new ZipArchive();
                if ($zip->open($tmpZip) !== true) {
                    $error = 'El archivo seleccionado no es un ZIP válido.';
                } else {
                    $rawEntries = [];
                    $traversalError = false;
                    for ($i = 0; $i < $zip->numFiles; $i++) {
                        $stat = $zip->statIndex($i);
                        $name = $stat['name'] ?? '';
                        if ($name === '' || substr($name, -1) === '/') {
                            continue;
                        }
                        $clean = plugin_upload_clean_path($name);
                        if ($clean === null) {
                            $traversalError = true;
                            break;
                        }
                        if (strpos($clean, '__MACOSX/') === 0 || basename($clean) === '.DS_Store') {
                            continue;
                        }
                        $rawEntries[$clean] = $i;
                    }

                    if ($traversalError) {
                        $error = 'El archivo ZIP contiene rutas no seguras.';
                    } else {
                        $prefix = plugin_upload_detect_prefix(array_keys($rawEntries));
                        if ($prefix === null) {
                            $error = 'No se encontró un archivo plugin.json válido en la raíz o carpeta principal del ZIP.';
                        } else {
                            $metaContent = $zip->getFromIndex($rawEntries[$prefix . 'plugin.json']);
                            $meta = is_string($metaContent) ? plugin_upload_validate_meta($metaContent) : null;
                            if (!$meta) {
                                $error = 'El archivo plugin.json no es válido o le falta un "id" alfanumérico.';
                            } else {
                                $filesMap = [];
                                foreach ($rawEntries as $clean => $idx) {
                                    if ($prefix !== '' && strpos($clean, $prefix) !== 0) {
                                        continue;
                                    }
                                    $rel = $prefix === '' ? $clean : substr($clean, strlen($prefix));
                                    if ($rel === '') {
                                        continue;
                                    }
                                    $content = $zip->getFromIndex($idx);
                                    if ($content !== false) {
                                        $filesMap[$rel] = $content;
                                    }
                                }
                                $targetDir = $pluginsDir . '/' . $meta['id'];
                                $existed = is_dir($targetDir);
                                plugin_upload_write_files($targetDir, $filesMap);
                                $msg = ($existed ? 'Plugin actualizado' : 'Plugin instalado') . ' correctamente: ' . ($meta['name'] ?? $meta['id']) . ' (' . count($filesMap) . ' archivos).';
                            }
                        }
                    }
                    $zip->close();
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
                } elseif (empty($rawEntries)) {
                    $error = 'La carpeta seleccionada no contiene archivos válidos.';
                } else {
                    $prefix = plugin_upload_detect_prefix(array_keys($rawEntries));
                    if ($prefix === null) {
                        $error = 'No se encontró un archivo plugin.json válido dentro de la carpeta subida.';
                    } else {
                        $metaContent = @file_get_contents($rawEntries[$prefix . 'plugin.json']);
                        $meta = is_string($metaContent) ? plugin_upload_validate_meta($metaContent) : null;
                        if (!$meta) {
                            $error = 'El archivo plugin.json no es válido o le falta un "id" alfanumérico.';
                        } else {
                            $filesMap = [];
                            foreach ($rawEntries as $clean => $tmpPath) {
                                if ($prefix !== '' && strpos($clean, $prefix) !== 0) {
                                    continue;
                                }
                                $rel = $prefix === '' ? $clean : substr($clean, strlen($prefix));
                                if ($rel === '') {
                                    continue;
                                }
                                $content = @file_get_contents($tmpPath);
                                if ($content !== false) {
                                    $filesMap[$rel] = $content;
                                }
                            }
                            $targetDir = $pluginsDir . '/' . $meta['id'];
                            $existed = is_dir($targetDir);
                            plugin_upload_write_files($targetDir, $filesMap);
                            $msg = ($existed ? 'Plugin actualizado' : 'Plugin instalado') . ' correctamente: ' . ($meta['name'] ?? $meta['id']) . ' (' . count($filesMap) . ' archivos).';
                        }
                    }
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
          <input type="hidden" name="action" value="upload_zip">
          <div style="font-weight:600;margin-bottom:.35rem">Subir archivo .zip</div>
          <p class="form-hint" style="margin-bottom:.75rem">El ZIP debe contener <code>plugin.json</code> en su raíz o dentro de la carpeta principal del plugin.</p>
          <div style="display:flex;gap:.5rem;align-items:center;flex-wrap:wrap">
            <input type="file" name="plugin_zip" accept=".zip,application/zip" required style="flex:1;min-width:0;font-size:.85rem">
            <button type="submit" class="btn btn-primary btn-sm">Subir ZIP</button>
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
