<?php
/**
 * Opciones del plugin Umami Analytics.
 *
 * Se carga desde admin/plugins.php después de enviar la cabecera HTML.
 */

if (!defined('ROOT_PATH')) {
    http_response_code(403);
    exit('Acceso no permitido.');
}

require_once __DIR__ . '/umami.php';

if (!function_exists('user_can') || !user_can('manage_settings')) {
    http_response_code(403);
    echo '<div class="alert alert-error">⚠ No tienes permisos para configurar Umami.</div>';
    return;
}

if (!function_exists('generate_csrf') || !function_exists('verify_csrf')) {
    echo '<div class="alert alert-error">⚠ No se pudo inicializar la seguridad del panel.</div>';
    return;
}

$csrf = generate_csrf();
$msg = '';
$error = '';
$config = umami_config();

if ($_SERVER['REQUEST_METHOD'] === 'POST') {
    if (!verify_csrf((string) ($_POST['csrf'] ?? ''))) {
        $error = 'Error de seguridad. Recarga la página e inténtalo de nuevo.';
    } else {
        $posted = [
            'enabled'    => !empty($_POST['enabled']),
            'script_url' => umami_normalize_script_url((string) ($_POST['script_url'] ?? '')),
            'website_id' => trim((string) ($_POST['website_id'] ?? '')),
        ];

        if ($posted['script_url'] !== '' && !umami_is_valid_script_url($posted['script_url'])) {
            $error = 'La URL del script no es válida. Debe empezar por http:// o https:// y apuntar al archivo script.js de tu Umami.';
        } elseif ($posted['website_id'] !== '' && !umami_is_valid_website_id($posted['website_id'])) {
            $error = 'El Website ID no es válido. Cópialo de Umami: solo puede contener letras, números, guiones y guiones bajos.';
        } elseif ($posted['enabled'] && ($posted['script_url'] === '' || $posted['website_id'] === '')) {
            $error = 'Para activar el seguimiento debes indicar la URL del script y el Website ID.';
        } elseif (umami_save_config($posted)) {
            $msg = 'Configuración de Umami guardada correctamente.';
            $config = $posted;
        } else {
            $error = 'No se pudo guardar content/umami.json. Revisa los permisos de la carpeta content.';
        }

        if ($error !== '') {
            $config = array_merge($config, $posted);
        }
    }
}

$scriptTag = umami_build_script_tag($config);
$isConfigured = $scriptTag !== '';
$statusLabel = empty($config['enabled'])
    ? 'Desactivado'
    : ($isConfigured ? 'Activo' : 'Sin configurar');
$statusStyle = empty($config['enabled'])
    ? 'background:rgba(107,114,128,0.15);color:#6b7280;'
    : ($isConfigured
        ? 'background:rgba(34,197,94,0.15);color:#16a34a;'
        : 'background:rgba(239,68,68,0.15);color:#dc2626;');

$origin = '';
$parsedUrl = parse_url((string) ($config['script_url'] ?? ''));
if (!empty($parsedUrl['scheme']) && !empty($parsedUrl['host'])) {
    $origin = $parsedUrl['scheme'] . '://' . $parsedUrl['host'];
    if (!empty($parsedUrl['port'])) {
        $origin .= ':' . $parsedUrl['port'];
    }
}
?>

<div style="max-width:900px;margin:0 auto;">

  <?php if ($msg): ?>
    <div class="alert alert-success" style="margin-bottom:1.5rem;">✓ <?= htmlspecialchars($msg) ?></div>
  <?php endif; ?>
  <?php if ($error): ?>
    <div class="alert alert-error" style="margin-bottom:1.5rem;">⚠ <?= htmlspecialchars($error) ?></div>
  <?php endif; ?>

  <div class="card" style="margin-bottom:1.5rem;border-left:4px solid #6366f1;">
    <div class="card-body" style="padding:1.5rem;">
      <div style="display:flex;justify-content:space-between;align-items:flex-start;gap:1rem;flex-wrap:wrap;">
        <div>
          <div style="display:flex;align-items:center;gap:0.65rem;margin-bottom:0.5rem;flex-wrap:wrap;">
            <span style="font-size:1.5rem;">📊</span>
            <h2 style="margin:0;font-size:1.25rem;font-weight:700;">Umami Analytics</h2>
            <span class="badge" style="<?= $statusStyle ?>font-size:0.75rem;padding:3px 9px;border-radius:20px;font-weight:700;">
              <?= htmlspecialchars($statusLabel) ?>
            </span>
          </div>
          <p style="margin:0;font-size:0.9rem;color:var(--muted);max-width:650px;line-height:1.5;">
            Este plugin añade el script de Umami a todas las páginas públicas del blog.
            No se carga en el panel de administración ni en las APIs internas, y no sustituye
            a las estadísticas nativas de KutBlog.
          </p>
        </div>
        <?php if ($origin !== ''): ?>
          <a href="<?= htmlspecialchars($origin) ?>" target="_blank" rel="noopener noreferrer" class="btn btn-secondary btn-sm">
            Abrir Umami ↗
          </a>
        <?php endif; ?>
      </div>
    </div>
  </div>

  <div class="card" style="margin-bottom:1.5rem;">
    <div class="card-header">
      <span class="card-title">Configuración de Umami</span>
    </div>
    <div class="card-body">
      <form method="POST" autocomplete="off">
        <input type="hidden" name="csrf" value="<?= htmlspecialchars($csrf) ?>">

        <div class="form-group">
          <label class="form-label" for="umami-script-url">URL del script de Umami</label>
          <input
            type="text"
            id="umami-script-url"
            name="script_url"
            class="form-control"
            value="<?= htmlspecialchars((string) ($config['script_url'] ?? '')) ?>"
            placeholder="https://umami.tudominio.com/script.js"
            spellcheck="false"
          >
          <small style="display:block;color:var(--muted);font-size:0.8rem;margin-top:0.4rem;">
            Es la dirección del archivo <code>script.js</code> de tu servidor Umami.
            Si escribes solo el dominio, se añadirá <code>https://</code> automáticamente.
          </small>
        </div>

        <div class="form-group">
          <label class="form-label" for="umami-website-id">Website ID</label>
          <input
            type="text"
            id="umami-website-id"
            name="website_id"
            class="form-control"
            value="<?= htmlspecialchars((string) ($config['website_id'] ?? '')) ?>"
            placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
            spellcheck="false"
          >
          <small style="display:block;color:var(--muted);font-size:0.8rem;margin-top:0.4rem;">
            Lo encontrarás en Umami, dentro de <strong>Sitios web → tu sitio → ID</strong>.
          </small>
        </div>

        <div class="form-group">
          <label style="display:flex;align-items:flex-start;gap:0.6rem;cursor:pointer;font-size:0.9rem;">
            <input type="checkbox" name="enabled" value="1" style="margin-top:0.2rem;" <?= !empty($config['enabled']) ? 'checked' : '' ?>>
            <span>
              <strong>Activar el seguimiento de Umami</strong><br>
              <span style="color:var(--muted);font-size:0.8rem;">
                Si lo desmarcas, el plugin seguirá activo pero no insertará ningún script.
              </span>
            </span>
          </label>
        </div>

        <div style="display:flex;align-items:center;gap:0.75rem;flex-wrap:wrap;padding-top:0.5rem;">
          <button type="submit" class="btn btn-primary">Guardar configuración</button>
          <?php if ($origin !== ''): ?>
            <a href="<?= htmlspecialchars($origin) ?>" target="_blank" rel="noopener noreferrer" style="font-size:0.85rem;color:var(--accent);">
              Ver el panel de Umami ↗
            </a>
          <?php endif; ?>
        </div>
      </form>
    </div>
  </div>

  <div class="card" style="margin-bottom:1.5rem;">
    <div class="card-header">
      <span class="card-title">Script que se insertará</span>
    </div>
    <div class="card-body">
      <?php if ($isConfigured): ?>
        <pre style="margin:0;padding:0.9rem;background:var(--surface2);border:1px solid var(--border);border-radius:6px;overflow-x:auto;font-size:0.8rem;line-height:1.5;"><code><?= htmlspecialchars($scriptTag) ?></code></pre>
        <p style="margin:0.75rem 0 0;font-size:0.82rem;color:var(--muted);">
          Se inserta antes de <code>&lt;/head&gt;</code> en las páginas públicas.
        </p>
      <?php else: ?>
        <div class="alert alert-error" style="margin:0;">
          ⚠ Umami todavía no se está cargando. Revisa la URL, el Website ID y que la casilla de activación esté marcada.
        </div>
      <?php endif; ?>
    </div>
  </div>

  <div class="card">
    <div class="card-header">
      <span class="card-title">Cómo obtener los datos</span>
    </div>
    <div class="card-body">
      <ol style="margin:0;padding-left:1.25rem;font-size:0.88rem;line-height:1.7;color:var(--text2);">
        <li>Entra en tu servidor de Umami y abre <strong>Sitios web</strong>.</li>
        <li>Crea un sitio para este blog o selecciona uno existente.</li>
        <li>Copia el <strong>Website ID</strong> y pégalo en el campo de arriba.</li>
        <li>Usa la URL del script que ofrece Umami, normalmente <code>https://tu-servidor/script.js</code>.</li>
        <li>Guarda los cambios y visita la portada del blog en una ventana privada.</li>
      </ol>
      <p style="margin:1rem 0 0;font-size:0.82rem;color:var(--muted);">
        Para desactivar Umami por completo, vuelve a <strong>Plugins</strong> y pulsa <strong>Desactivar</strong>.
        Si solo quieres pausarlo sin desinstalarlo, desmarca la casilla de activación.
      </p>
    </div>
  </div>

</div>
