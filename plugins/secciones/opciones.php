<?php
defined('ROOT_PATH') || exit;
require_once __DIR__ . '/secciones.php';

$sec_msg = '';
$sec_err = '';
$sections = sec_list();

if ($_SERVER['REQUEST_METHOD'] === 'POST' && verify_csrf($_POST['csrf_token'] ?? '')) {
    $op = $_POST['sec_op'] ?? '';
    if ($op === 'create') {
        $name = trim((string)($_POST['name'] ?? ''));
        $slug = sec_slugify((string)($_POST['slug'] ?: $name));
        $desc = trim((string)($_POST['description'] ?? ''));
        if ($name === '' || $slug === '') {
            $sec_err = 'El nombre y el slug son obligatorios.';
        } elseif (sec_get($slug) !== null) {
            $sec_err = 'Ya existe una sección con ese slug.';
        } else {
            $sections[] = [
                'slug'        => $slug,
                'name'        => $name,
                'description' => $desc,
                'created_at'  => date('c'),
            ];
            sec_save_all($sections);
            $sec_msg = 'Sección creada correctamente.';
        }
    } elseif ($op === 'delete') {
        $targetSlug = trim((string)($_POST['target_slug'] ?? ''));
        $sections = array_values(array_filter($sections, fn($s) => ($s['slug'] ?? '') !== $targetSlug));
        sec_save_all($sections);
        $sec_msg = 'Sección eliminada (los artículos conservan su URL y contenido).';
    }
}

$sections = sec_list();
$base = rtrim((string)base_url(), '/');
?>

<?php if ($sec_msg): ?><div class="alert alert-success" style="margin-bottom:1rem;"><?= htmlspecialchars($sec_msg) ?></div><?php endif; ?>
<?php if ($sec_err): ?><div class="alert alert-error" style="margin-bottom:1rem;"><?= htmlspecialchars($sec_err) ?></div><?php endif; ?>

<div style="display:grid;grid-template-columns:1fr 1.4fr;gap:1.5rem;align-items:start;">
  <div class="card">
    <div class="card-header"><span class="card-title">Nueva sección</span></div>
    <div class="card-body">
      <form method="post" style="display:flex;flex-direction:column;gap:0.9rem;">
        <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(csrf_token()) ?>">
        <input type="hidden" name="sec_op" value="create">
        <div class="form-group">
          <label class="form-label">Nombre</label>
          <input type="text" name="name" class="form-control" placeholder="Ej: Notas rápidas" required>
        </div>
        <div class="form-group">
          <label class="form-label">Slug (URL)</label>
          <input type="text" name="slug" class="form-control" placeholder="Ej: notas (opcional)">
          <small style="color:var(--muted);">URL pública: <code>/section/{slug}</code></small>
        </div>
        <div class="form-group">
          <label class="form-label">Descripción</label>
          <textarea name="description" class="form-control" rows="2" placeholder="Descripción para el feed RSS"></textarea>
        </div>
        <button type="submit" class="btn btn-primary">Crear sección</button>
      </form>
    </div>
  </div>

  <div class="card">
    <div class="card-header"><span class="card-title"><?= count($sections) ?> secciones configuradas</span></div>
    <?php if (empty($sections)): ?>
      <div class="card-body" style="color:var(--muted);">Aún no hay secciones creadas.</div>
    <?php else: ?>
      <table class="table">
        <thead>
          <tr>
            <th>Sección</th>
            <th>Rutas</th>
            <th style="text-align:right;">Acción</th>
          </tr>
        </thead>
        <tbody>
          <?php foreach ($sections as $s):
              $sUrl = $base . '/section/' . rawurlencode($s['slug']);
              $rssUrl = $sUrl . '/rss.xml';
          ?>
          <tr>
            <td>
              <strong><?= htmlspecialchars($s['name']) ?></strong><br>
              <small style="color:var(--muted);">/section/<?= htmlspecialchars($s['slug']) ?></small>
            </td>
            <td style="font-size:0.84rem;">
              <a href="<?= htmlspecialchars($sUrl) ?>" target="_blank">Portada ↗</a> ·
              <a href="<?= htmlspecialchars($rssUrl) ?>" target="_blank">RSS ↗</a>
            </td>
            <td style="text-align:right;">
              <form method="post" onsubmit="return confirm('¿Eliminar esta sección?')" style="display:inline;">
                <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(csrf_token()) ?>">
                <input type="hidden" name="sec_op" value="delete">
                <input type="hidden" name="target_slug" value="<?= htmlspecialchars($s['slug']) ?>">
                <button type="submit" class="btn btn-danger btn-sm">Eliminar</button>
              </form>
            </td>
          </tr>
          <?php endforeach; ?>
        </tbody>
      </table>
    <?php endif; ?>
  </div>
</div>
