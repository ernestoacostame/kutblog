<?php
defined('ROOT_PATH') || exit;
require_once __DIR__ . '/fediverse-account.php';

$fa_msg = '';
$fa_err = '';

if ($_SERVER['REQUEST_METHOD'] === 'POST' && isset($_POST['fa_save'])) {
    if (!verify_csrf($_POST['csrf_token'] ?? '')) {
        $fa_err = 'Token CSRF inválido.';
    } else {
        $inst = trim((string)($_POST['instance_url'] ?? ''));
        $tok  = trim((string)($_POST['access_token'] ?? ''));
        $vis  = trim((string)($_POST['visibility'] ?? 'public'));
        $auto = !empty($_POST['auto_publish']);

        $acct = '';
        if ($inst !== '' && $tok !== '') {
            $check = fa_verify_credentials($inst, $tok);
            if ($check['ok']) {
                $acct = $check['acct'];
                $fa_msg = 'Configuración guardada y cuenta verificada: ' . $acct;
            } else {
                $fa_err = 'Configuración guardada, pero falló la verificación: ' . $check['error'];
            }
        } else {
            $fa_msg = 'Configuración guardada.';
        }

        fa_save_config([
            'instance_url' => $inst,
            'access_token' => $tok,
            'visibility'   => $vis,
            'auto_publish' => $auto,
            'account_acct' => $acct,
        ]);
    }
}

$cfg = fa_config();
?>

<?php if ($fa_msg): ?>
  <div class="alert alert-success" style="margin-bottom:1rem;"><?= htmlspecialchars($fa_msg) ?></div>
<?php endif; ?>
<?php if ($fa_err): ?>
  <div class="alert alert-error" style="margin-bottom:1rem;"><?= htmlspecialchars($fa_err) ?></div>
<?php endif; ?>

<div class="card" style="max-width:680px;">
  <div class="card-header">
    <div>
      <div class="card-title">Fediverso (Cuenta)</div>
      <div class="card-subtitle">Publica tus artículos directamente en cualquier cuenta e instancia de Mastodon o KutSocial.</div>
    </div>
  </div>

  <?php if (!empty($cfg['account_acct'])): ?>
    <div style="margin-bottom:1rem; padding:10px 14px; border-radius:8px; background:var(--surface2); border:1px solid var(--border); font-size:0.9rem;">
      Cuenta conectada: <strong><?= htmlspecialchars($cfg['account_acct']) ?></strong>
    </div>
  <?php endif; ?>

  <form method="post" style="display:flex; flex-direction:column; gap:1rem;">
    <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(csrf_token()) ?>">
    <input type="hidden" name="fa_save" value="1">

    <div class="form-group">
      <label for="fa_instance_url">URL de la instancia</label>
      <input type="url" id="fa_instance_url" name="instance_url" class="form-control"
             placeholder="https://mastodon.social o https://ernestoacosta.org"
             value="<?= htmlspecialchars($cfg['instance_url']) ?>" required>
      <small style="color:var(--muted);">Puedes usar cualquier instancia de Mastodon, KutSocial, Pleroma o GoToSocial.</small>
    </div>

    <div class="form-group">
      <label for="fa_access_token">Access Token</label>
      <input type="password" id="fa_access_token" name="access_token" class="form-control"
             placeholder="Pega aquí tu token de acceso"
             value="<?= htmlspecialchars($cfg['access_token']) ?>" autocomplete="off">
      <small style="color:var(--muted);">En Mastodon/KutSocial: Preferencias → Desarrollo → Nueva aplicación (permisos <code>write:statuses</code> y <code>write:media</code>) → copia "Tu clave de acceso".</small>
    </div>

    <div class="form-group">
      <label for="fa_visibility">Visibilidad por defecto</label>
      <select id="fa_visibility" name="visibility" class="form-control">
        <option value="public" <?= $cfg['visibility'] === 'public' ? 'selected' : '' ?>>Pública</option>
        <option value="unlisted" <?= $cfg['visibility'] === 'unlisted' ? 'selected' : '' ?>>Sin listar</option>
        <option value="private" <?= $cfg['visibility'] === 'private' ? 'selected' : '' ?>>Solo seguidores</option>
      </select>
    </div>

    <label style="display:flex; align-items:center; gap:8px; cursor:pointer;">
      <input type="checkbox" name="auto_publish" value="1" <?= !empty($cfg['auto_publish']) ? 'checked' : '' ?>>
      <span>Marcar por defecto "Publicar en Fediverso (Cuenta)" al crear o publicar un artículo</span>
    </label>

    <div>
      <button type="submit" class="btn btn-primary">Guardar y verificar cuenta</button>
    </div>
  </form>
</div>
