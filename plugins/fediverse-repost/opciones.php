<?php
defined('ROOT_PATH') || exit;
require_once __DIR__ . '/fediverse-repost.php';
fr_ensure_content_loaded();

$frMsg = '';
$frErr = '';
$data  = fr_load_data();
$baseUrl = rtrim((string)base_url(), '/');
$selfUrl = $baseUrl . '/admin/plugins.php?action=settings&plugin=fediverse-repost';

if ($_SERVER['REQUEST_METHOD'] === 'POST') {
    if (!verify_csrf($_POST['csrf_token'] ?? '')) {
        $frErr = 'Token CSRF inválido.';
    } else {
        $act = (string)($_POST['fr_action'] ?? '');

        if ($act === 'save_rule') {
            $editId = trim((string)($_POST['rule_id'] ?? ''));
            $existing = null;
            $existingIdx = null;
            foreach ($data['rules'] as $idx => $r) {
                if (($r['id'] ?? '') === $editId) {
                    $existing = $r;
                    $existingIdx = $idx;
                    break;
                }
            }

            $rule = fr_sanitize_rule([
                'name'              => $_POST['name'] ?? '',
                'enabled'           => !empty($_POST['enabled']),
                'quantity'          => $_POST['quantity'] ?? 1,
                'period'            => $_POST['period'] ?? 'day',
                'date_range_mode'   => $_POST['date_range_mode'] ?? 'all',
                'range_value'       => $_POST['range_value'] ?? 1,
                'range_unit'        => $_POST['range_unit'] ?? 'months',
                'date_from'         => $_POST['date_from'] ?? '',
                'date_to'           => $_POST['date_to'] ?? '',
                'time_mode'         => $_POST['time_mode'] ?? 'random',
                'fixed_times'       => $_POST['fixed_times'] ?? '09:00',
                'random_start'      => $_POST['random_start'] ?? '08:00',
                'random_end'        => $_POST['random_end'] ?? '22:00',
                'selection_mode'    => $_POST['selection_mode'] ?? 'random',
                'avoid_repeat_days' => $_POST['avoid_repeat_days'] ?? 30,
                'custom_prefix'     => $_POST['custom_prefix'] ?? '',
            ], $existing);

            $generated = fr_generate_for_rule($data, $rule, true);
            if ($existingIdx !== null) {
                $data['rules'][$existingIdx] = $rule;
                $frMsg = "Configuración actualizada. Se programaron {$generated} toot(s) en la cola.";
            } else {
                $data['rules'][] = $rule;
                $frMsg = "Configuración creada. Se programaron {$generated} toot(s) en la cola.";
            }
            fr_save_data($data);
        } elseif ($act === 'toggle_rule') {
            $rid = (string)($_POST['rule_id'] ?? '');
            foreach ($data['rules'] as &$r) {
                if (($r['id'] ?? '') === $rid) {
                    $r['enabled'] = empty($r['enabled']);
                    $r['updated_at'] = date('c');
                    if ($r['enabled']) {
                        $gen = fr_generate_for_rule($data, $r, true);
                        $frMsg = "Configuración activada ({$gen} toot(s) programados).";
                    } else {
                        // Clear pending items of paused rule
                        $data['queue'] = array_values(array_filter(
                            $data['queue'],
                            static fn(array $q): bool => !(($q['rule_id'] ?? '') === $rid && ($q['status'] ?? '') === 'pending')
                        ));
                        $frMsg = 'Configuración pausada y sus toots pendientes fueron retirados de la cola.';
                    }
                    break;
                }
            }
            unset($r);
            fr_save_data($data);
        } elseif ($act === 'regen_rule') {
            $rid = (string)($_POST['rule_id'] ?? '');
            foreach ($data['rules'] as &$r) {
                if (($r['id'] ?? '') === $rid) {
                    $gen = fr_generate_for_rule($data, $r, true);
                    $frMsg = "Cola regenerada para «{$r['name']}»: {$gen} toot(s) programados.";
                    break;
                }
            }
            unset($r);
            fr_save_data($data);
        } elseif ($act === 'delete_rule') {
            $rid = (string)($_POST['rule_id'] ?? '');
            $data['rules'] = array_values(array_filter($data['rules'], static fn(array $r): bool => ($r['id'] ?? '') !== $rid));
            $data['queue'] = array_values(array_filter(
                $data['queue'],
                static fn(array $q): bool => !(($q['rule_id'] ?? '') === $rid && ($q['status'] ?? '') === 'pending')
            ));
            fr_save_data($data);
            $frMsg = 'Configuración y sus toots pendientes eliminados.';
        } elseif ($act === 'edit_toot') {
            $tid = (string)($_POST['toot_id'] ?? '');
            $newDt = trim((string)($_POST['scheduled_at'] ?? ''));
            $newSlug = trim((string)($_POST['slug'] ?? ''));
            $ts = strtotime(str_replace('T', ' ', $newDt));
            if (!$ts) {
                $frErr = 'Fecha u hora inválida.';
            } else {
                foreach ($data['queue'] as &$q) {
                    if (($q['id'] ?? '') === $tid && ($q['status'] ?? '') === 'pending') {
                        $q['scheduled_at'] = date('Y-m-d H:i:s', $ts);
                        if ($newSlug !== '') {
                            $post = get_content('articles', $newSlug);
                            if ($post) {
                                $q['slug'] = $post['slug'];
                                $q['title'] = (string)($post['title'] ?? $post['slug']);
                            }
                        }
                        $frMsg = 'Toot programado actualizado.';
                        break;
                    }
                }
                unset($q);
                fr_save_data($data);
            }
        } elseif ($act === 'send_now_toot') {
            $tid = (string)($_POST['toot_id'] ?? '');
            $rulesById = [];
            foreach ($data['rules'] as $r) $rulesById[$r['id']] = $r;
            foreach ($data['queue'] as &$q) {
                if (($q['id'] ?? '') === $tid) {
                    $post = get_content('articles', (string)($q['slug'] ?? ''));
                    if (!$post) {
                        $q['status'] = 'failed';
                        $q['error'] = 'Artículo no encontrado.';
                        $q['sent_at'] = date('Y-m-d H:i:s');
                        $frErr = 'El artículo ya no existe.';
                    } else {
                        $prefix = (string)($rulesById[$q['rule_id'] ?? '']['custom_prefix'] ?? '');
                        $res = fr_send_post($post, $prefix);
                        $q['sent_at'] = date('Y-m-d H:i:s');
                        if (!empty($res['ok'])) {
                            $q['status'] = 'sent';
                            $q['toot_url'] = (string)($res['url'] ?? '');
                            $q['error'] = '';
                            $frMsg = 'Toot enviado al Fediverso correctamente.';
                        } else {
                            $q['status'] = 'failed';
                            $q['error'] = (string)($res['error'] ?? 'Error al enviar.');
                            $frErr = 'Error al enviar toot: ' . $q['error'];
                        }
                    }
                    break;
                }
            }
            unset($q);
            fr_save_data($data);
        } elseif ($act === 'delete_toot') {
            $tid = (string)($_POST['toot_id'] ?? '');
            $data['queue'] = array_values(array_filter($data['queue'], static fn(array $q): bool => ($q['id'] ?? '') !== $tid));
            fr_save_data($data);
            $frMsg = 'Toot eliminado de la cola.';
        } elseif ($act === 'run_queue_now') {
            $run = fr_run_due_queue(10);
            $data = fr_load_data();
            $frMsg = sprintf('Cola procesada — Generados: %d, Enviados: %d, Fallidos: %d.', $run['generated'], $run['sent'], $run['failed']);
        } elseif ($act === 'clear_history') {
            $data['queue'] = array_values(array_filter($data['queue'], static fn(array $q): bool => ($q['status'] ?? '') === 'pending'));
            fr_save_data($data);
            $frMsg = 'Historial de enviados/fallidos limpiado.';
        }
    }
}

$backend = fr_fediverse_backend();
$editingRule = null;
$editRuleId = trim((string)($_GET['edit'] ?? ''));
if ($editRuleId !== '') {
    foreach ($data['rules'] as $r) {
        if (($r['id'] ?? '') === $editRuleId) {
            $editingRule = $r;
            break;
        }
    }
}

$rulesById = [];
foreach ($data['rules'] as $r) {
    $rulesById[$r['id']] = $r;
}

$pendingQueue = array_values(array_filter($data['queue'], static fn(array $q): bool => ($q['status'] ?? '') === 'pending'));
$historyQueue = array_values(array_filter($data['queue'], static fn(array $q): bool => ($q['status'] ?? '') !== 'pending'));

$publishedArticles = array_values(array_filter(
    get_content_index('articles', false),
    static fn(array $a): bool => ($a['status'] ?? 'draft') === 'published'
));

$periodLabels = [
    'day'   => 'al día',
    'week'  => 'a la semana',
    'month' => 'al mes',
    'year'  => 'al año',
];
$unitLabels = [
    'days'   => 'día(s)',
    'months' => 'mes(es)',
    'years'  => 'año(s)',
];
?>

<?php if ($frMsg): ?>
  <div class="alert alert-success" style="margin-bottom:1rem;"><?= htmlspecialchars($frMsg) ?></div>
<?php endif; ?>
<?php if ($frErr): ?>
  <div class="alert alert-error" style="margin-bottom:1rem;"><?= htmlspecialchars($frErr) ?></div>
<?php endif; ?>

<!-- Estado del backend Fediverso -->
<div class="card" style="margin-bottom:1.25rem;">
  <div class="card-header" style="display:flex;justify-content:space-between;align-items:center;gap:1rem;flex-wrap:wrap;">
    <div>
      <div class="card-title">Fediverso (Republicar Artículos)</div>
      <div class="card-subtitle">Programa toots automáticos con artículos ya publicados previamente.</div>
    </div>
    <form method="post" style="margin:0;">
      <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
      <input type="hidden" name="fr_action" value="run_queue_now">
      <button type="submit" class="btn btn-secondary btn-sm">▶ Ejecutar cola ahora</button>
    </form>
  </div>

  <div style="display:flex;flex-direction:column;gap:0.65rem;">
    <div style="padding:10px 14px;border-radius:8px;background:var(--surface2);border:1px solid <?= $backend['ready'] ? 'var(--border)' : '#ef4444' ?>;font-size:0.9rem;display:flex;justify-content:space-between;align-items:center;gap:1rem;flex-wrap:wrap;">
      <div>
        <strong>Backend activo:</strong> <?= htmlspecialchars($backend['label']) ?> —
        <span style="color:<?= $backend['ready'] ? 'var(--muted)' : '#f87171' ?>;"><?= htmlspecialchars($backend['detail']) ?></span>
      </div>
      <?php if (!$backend['ready']): ?>
        <a href="<?= htmlspecialchars($baseUrl) ?>/admin/plugins.php" class="btn btn-primary btn-sm">Ir a Plugins</a>
      <?php endif; ?>
    </div>
    <div style="font-size:0.82rem;color:var(--muted);">
      Los toots se envían automáticamente con el tráfico del blog (pseudo-cron). Para precisión exacta al minuto, puedes añadir a tu crontab:
      <code style="background:var(--surface2);padding:2px 6px;border-radius:4px;">* * * * * php <?= htmlspecialchars(__DIR__) ?>/cron.php &gt; /dev/null 2&gt;&amp;1</code>
    </div>
  </div>
</div>

<!-- Formulario Crear / Editar Configuración -->
<div class="card" style="margin-bottom:1.25rem;">
  <div class="card-header" style="display:flex;justify-content:space-between;align-items:center;gap:1rem;flex-wrap:wrap;">
    <div>
      <div class="card-title"><?= $editingRule ? 'Editar configuración' : 'Nueva configuración de republicación' ?></div>
      <div class="card-subtitle">Define cuántos toots enviar, de qué rango de fechas y a qué hora publicarlos.</div>
    </div>
    <?php if ($editingRule): ?>
      <a href="<?= htmlspecialchars($selfUrl) ?>" class="btn btn-secondary btn-sm">Cancelar edición</a>
    <?php endif; ?>
  </div>

  <form method="post" style="display:flex;flex-direction:column;gap:1rem;">
    <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
    <input type="hidden" name="fr_action" value="save_rule">
    <input type="hidden" name="rule_id" value="<?= htmlspecialchars($editingRule['id'] ?? '') ?>">

    <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:1rem;">
      <div class="form-group">
        <label for="fr_name">Nombre de la configuración</label>
        <input type="text" id="fr_name" name="name" class="form-control" required
               placeholder="Ej: Clásicos del archivo"
               value="<?= htmlspecialchars($editingRule['name'] ?? '') ?>">
      </div>

      <div class="form-group">
        <label for="fr_quantity">Cantidad de toots</label>
        <div style="display:flex;gap:8px;">
          <input type="number" id="fr_quantity" name="quantity" class="form-control" min="1" max="100" required
                 style="width:95px;" value="<?= (int)($editingRule['quantity'] ?? 1) ?>">
          <select name="period" class="form-control" style="flex:1;">
            <?php $curPeriod = $editingRule['period'] ?? 'day'; ?>
            <option value="day" <?= $curPeriod === 'day' ? 'selected' : '' ?>>Al día</option>
            <option value="week" <?= $curPeriod === 'week' ? 'selected' : '' ?>>A la semana</option>
            <option value="month" <?= $curPeriod === 'month' ? 'selected' : '' ?>>Al mes</option>
            <option value="year" <?= $curPeriod === 'year' ? 'selected' : '' ?>>Al año</option>
          </select>
        </div>
      </div>

      <div class="form-group">
        <label for="fr_selection_mode">Orden de selección</label>
        <select id="fr_selection_mode" name="selection_mode" class="form-control">
          <?php $curSel = $editingRule['selection_mode'] ?? 'random'; ?>
          <option value="random" <?= $curSel === 'random' ? 'selected' : '' ?>>Aleatorio</option>
          <option value="oldest_first" <?= $curSel === 'oldest_first' ? 'selected' : '' ?>>Más antiguos primero</option>
          <option value="newest_first" <?= $curSel === 'newest_first' ? 'selected' : '' ?>>Más recientes primero</option>
        </select>
      </div>
    </div>

    <!-- Rango de fechas de artículos -->
    <div style="padding:12px 14px;border-radius:8px;background:var(--surface2);border:1px solid var(--border);display:flex;flex-direction:column;gap:0.75rem;">
      <strong style="font-size:0.9rem;">Rango de fechas de los artículos</strong>
      <?php $curRangeMode = $editingRule['date_range_mode'] ?? 'all'; ?>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:1rem;align-items:end;">
        <div class="form-group" style="margin:0;">
          <label for="fr_date_range_mode">Filtro de fecha</label>
          <select id="fr_date_range_mode" name="date_range_mode" class="form-control" onchange="frToggleRangeFields()">
            <option value="all" <?= $curRangeMode === 'all' ? 'selected' : '' ?>>Todos los artículos publicados</option>
            <option value="last" <?= $curRangeMode === 'last' ? 'selected' : '' ?>>Publicados en los últimos...</option>
            <option value="older_than" <?= $curRangeMode === 'older_than' ? 'selected' : '' ?>>Publicados hace más de...</option>
            <option value="between" <?= $curRangeMode === 'between' ? 'selected' : '' ?>>Entre dos fechas exactas</option>
          </select>
        </div>

        <div id="fr_rel_fields" style="display:flex;gap:8px;">
          <div class="form-group" style="margin:0;width:100px;">
            <label for="fr_range_value">Cantidad</label>
            <input type="number" id="fr_range_value" name="range_value" class="form-control" min="1" max="3650"
                   value="<?= (int)($editingRule['range_value'] ?? 6) ?>">
          </div>
          <div class="form-group" style="margin:0;flex:1;">
            <label for="fr_range_unit">Unidad</label>
            <?php $curUnit = $editingRule['range_unit'] ?? 'months'; ?>
            <select id="fr_range_unit" name="range_unit" class="form-control">
              <option value="days" <?= $curUnit === 'days' ? 'selected' : '' ?>>Días</option>
              <option value="months" <?= $curUnit === 'months' ? 'selected' : '' ?>>Meses</option>
              <option value="years" <?= $curUnit === 'years' ? 'selected' : '' ?>>Años</option>
            </select>
          </div>
        </div>

        <div id="fr_abs_fields" style="display:flex;gap:8px;">
          <div class="form-group" style="margin:0;flex:1;">
            <label for="fr_date_from">Desde</label>
            <input type="date" id="fr_date_from" name="date_from" class="form-control"
                   value="<?= htmlspecialchars($editingRule['date_from'] ?? '') ?>">
          </div>
          <div class="form-group" style="margin:0;flex:1;">
            <label for="fr_date_to">Hasta</label>
            <input type="date" id="fr_date_to" name="date_to" class="form-control"
                   value="<?= htmlspecialchars($editingRule['date_to'] ?? '') ?>">
          </div>
        </div>
      </div>
    </div>

    <!-- Hora de publicación -->
    <div style="padding:12px 14px;border-radius:8px;background:var(--surface2);border:1px solid var(--border);display:flex;flex-direction:column;gap:0.75rem;">
      <strong style="font-size:0.9rem;">Hora de publicación de cada toot</strong>
      <?php $curTimeMode = $editingRule['time_mode'] ?? 'random'; ?>
      <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:1rem;align-items:end;">
        <div class="form-group" style="margin:0;">
          <label for="fr_time_mode">Modo de horario</label>
          <select id="fr_time_mode" name="time_mode" class="form-control" onchange="frToggleTimeFields()">
            <option value="random" <?= $curTimeMode === 'random' ? 'selected' : '' ?>>Hora aleatoria (Random)</option>
            <option value="fixed" <?= $curTimeMode === 'fixed' ? 'selected' : '' ?>>Hora fija</option>
          </select>
        </div>

        <div id="fr_fixed_fields" class="form-group" style="margin:0;">
          <label for="fr_fixed_times">Hora(s) fija(s) (HH:MM)</label>
          <input type="text" id="fr_fixed_times" name="fixed_times" class="form-control"
                 placeholder="09:00 o 09:00, 15:30, 20:00"
                 value="<?= htmlspecialchars(implode(', ', $editingRule['fixed_times'] ?? ['09:00'])) ?>">
          <small style="color:var(--muted);">Separa varias horas con coma si envías más de 1 toot al día.</small>
        </div>

        <div id="fr_random_fields" style="display:flex;gap:8px;">
          <div class="form-group" style="margin:0;flex:1;">
            <label for="fr_random_start">Desde (hora)</label>
            <input type="time" id="fr_random_start" name="random_start" class="form-control"
                   value="<?= htmlspecialchars($editingRule['random_start'] ?? '08:00') ?>">
          </div>
          <div class="form-group" style="margin:0;flex:1;">
            <label for="fr_random_end">Hasta (hora)</label>
            <input type="time" id="fr_random_end" name="random_end" class="form-control"
                   value="<?= htmlspecialchars($editingRule['random_end'] ?? '22:00') ?>">
          </div>
        </div>
      </div>
    </div>

    <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:1rem;">
      <div class="form-group">
        <label for="fr_avoid_repeat_days">No repetir mismo artículo durante (días)</label>
        <input type="number" id="fr_avoid_repeat_days" name="avoid_repeat_days" class="form-control" min="0" max="3650"
               value="<?= (int)($editingRule['avoid_repeat_days'] ?? 30) ?>">
      </div>
      <div class="form-group">
        <label for="fr_custom_prefix">Prefijo o hashtags opcionales</label>
        <input type="text" id="fr_custom_prefix" name="custom_prefix" class="form-control"
               placeholder="Ej: 🔁 Del archivo:"
               value="<?= htmlspecialchars($editingRule['custom_prefix'] ?? '') ?>">
      </div>
    </div>

    <label style="display:flex;align-items:center;gap:8px;cursor:pointer;">
      <input type="checkbox" name="enabled" value="1" <?= ($editingRule === null || !empty($editingRule['enabled'])) ? 'checked' : '' ?>>
      <span>Configuración activa (generar y enviar toots automáticamente)</span>
    </label>

    <div>
      <button type="submit" class="btn btn-primary"><?= $editingRule ? 'Guardar cambios y regenerar cola' : 'Crear configuración y programar toots' ?></button>
    </div>
  </form>
</div>

<!-- Configuraciones guardadas -->
<div class="card" style="margin-bottom:1.25rem;">
  <div class="card-header">
    <div>
      <div class="card-title">Configuraciones guardadas (<?= count($data['rules']) ?>)</div>
      <div class="card-subtitle">Edita, pausa, regenera o elimina tus reglas de republicación.</div>
    </div>
  </div>

  <?php if (empty($data['rules'])): ?>
    <p style="color:var(--muted);margin:0;">No hay configuraciones creadas todavía.</p>
  <?php else: ?>
    <div style="overflow-x:auto;">
      <table class="table" style="width:100%;border-collapse:collapse;font-size:0.88rem;">
        <thead>
          <tr>
            <th style="text-align:left;padding:8px 10px;">Nombre</th>
            <th style="text-align:left;padding:8px 10px;">Frecuencia</th>
            <th style="text-align:left;padding:8px 10px;">Rango de artículos</th>
            <th style="text-align:left;padding:8px 10px;">Horario</th>
            <th style="text-align:left;padding:8px 10px;">Elegibles</th>
            <th style="text-align:left;padding:8px 10px;">Estado</th>
            <th style="text-align:right;padding:8px 10px;">Acciones</th>
          </tr>
        </thead>
        <tbody>
          <?php foreach ($data['rules'] as $r):
            $eligibleCount = count(fr_filter_articles_for_rule($r));
            $mode = $r['date_range_mode'] ?? 'all';
            if ($mode === 'last') {
                $rangeText = 'Últimos ' . (int)$r['range_value'] . ' ' . ($unitLabels[$r['range_unit'] ?? 'months'] ?? '');
            } elseif ($mode === 'older_than') {
                $rangeText = 'Más de ' . (int)$r['range_value'] . ' ' . ($unitLabels[$r['range_unit'] ?? 'months'] ?? '');
            } elseif ($mode === 'between') {
                $rangeText = ($r['date_from'] ?: '...') . ' → ' . ($r['date_to'] ?: '...');
            } else {
                $rangeText = 'Todos los publicados';
            }
            $timeText = ($r['time_mode'] ?? 'random') === 'fixed'
                ? ('Fija: ' . implode(', ', $r['fixed_times'] ?? ['09:00']))
                : ('Random: ' . ($r['random_start'] ?? '08:00') . '–' . ($r['random_end'] ?? '22:00'));
          ?>
            <tr style="border-top:1px solid var(--border);">
              <td style="padding:10px;"><strong><?= htmlspecialchars($r['name']) ?></strong></td>
              <td style="padding:10px;"><?= (int)$r['quantity'] ?> <?= htmlspecialchars($periodLabels[$r['period'] ?? 'day'] ?? '') ?></td>
              <td style="padding:10px;"><?= htmlspecialchars($rangeText) ?></td>
              <td style="padding:10px;"><?= htmlspecialchars($timeText) ?></td>
              <td style="padding:10px;"><?= $eligibleCount ?> artículo(s)</td>
              <td style="padding:10px;">
                <span style="padding:2px 8px;border-radius:999px;font-size:0.78rem;font-weight:600;background:<?= !empty($r['enabled']) ? 'rgba(16,185,129,0.18)' : 'rgba(148,163,184,0.18)' ?>;color:<?= !empty($r['enabled']) ? '#34d399' : '#94a3b8' ?>;">
                  <?= !empty($r['enabled']) ? 'Activa' : 'Pausada' ?>
                </span>
              </td>
              <td style="padding:10px;text-align:right;white-space:nowrap;">
                <a href="<?= htmlspecialchars($selfUrl . '&edit=' . urlencode($r['id'])) ?>" class="btn btn-secondary btn-sm">Editar</a>
                <form method="post" style="display:inline;">
                  <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                  <input type="hidden" name="fr_action" value="toggle_rule">
                  <input type="hidden" name="rule_id" value="<?= htmlspecialchars($r['id']) ?>">
                  <button type="submit" class="btn btn-secondary btn-sm"><?= !empty($r['enabled']) ? 'Pausar' : 'Activar' ?></button>
                </form>
                <form method="post" style="display:inline;">
                  <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                  <input type="hidden" name="fr_action" value="regen_rule">
                  <input type="hidden" name="rule_id" value="<?= htmlspecialchars($r['id']) ?>">
                  <button type="submit" class="btn btn-secondary btn-sm" title="Regenerar cola">↻ Cola</button>
                </form>
                <form method="post" style="display:inline;" onsubmit="return confirm('¿Eliminar esta configuración y sus toots pendientes?');">
                  <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                  <input type="hidden" name="fr_action" value="delete_rule">
                  <input type="hidden" name="rule_id" value="<?= htmlspecialchars($r['id']) ?>">
                  <button type="submit" class="btn btn-danger btn-sm">Borrar</button>
                </form>
              </td>
            </tr>
          <?php endforeach; ?>
        </tbody>
      </table>
    </div>
  <?php endif; ?>
</div>

<!-- Cola de toots programados -->
<div class="card" style="margin-bottom:1.25rem;">
  <div class="card-header">
    <div>
      <div class="card-title">Toots programados (<?= count($pendingQueue) ?>)</div>
      <div class="card-subtitle">Edita la fecha/hora o el artículo de un toot programado, envíalo ahora o bórralo.</div>
    </div>
  </div>

  <?php if (empty($pendingQueue)): ?>
    <p style="color:var(--muted);margin:0;">No hay toots pendientes en la cola.</p>
  <?php else: ?>
    <div style="overflow-x:auto;">
      <table class="table" style="width:100%;border-collapse:collapse;font-size:0.88rem;">
        <thead>
          <tr>
            <th style="text-align:left;padding:8px 10px;">Programado para</th>
            <th style="text-align:left;padding:8px 10px;">Artículo</th>
            <th style="text-align:left;padding:8px 10px;">Configuración</th>
            <th style="text-align:right;padding:8px 10px;">Acciones</th>
          </tr>
        </thead>
        <tbody>
          <?php foreach ($pendingQueue as $q):
            $ruleName = $rulesById[$q['rule_id'] ?? '']['name'] ?? 'Manual / Eliminada';
            $dtVal = date('Y-m-d\TH:i', strtotime((string)$q['scheduled_at']));
          ?>
            <tr style="border-top:1px solid var(--border);">
              <td style="padding:10px;white-space:nowrap;"><?= htmlspecialchars($q['scheduled_at']) ?></td>
              <td style="padding:10px;">
                <a href="<?= htmlspecialchars($baseUrl . '/article/' . rawurlencode($q['slug'])) ?>" target="_blank" style="color:var(--accent);text-decoration:none;">
                  <?= htmlspecialchars($q['title'] ?: $q['slug']) ?>
                </a>
              </td>
              <td style="padding:10px;color:var(--muted);"><?= htmlspecialchars($ruleName) ?></td>
              <td style="padding:10px;text-align:right;white-space:nowrap;">
                <button type="button" class="btn btn-secondary btn-sm"
                        onclick='frOpenEditToot(<?= json_encode($q["id"]) ?>, <?= json_encode($dtVal) ?>, <?= json_encode($q["slug"]) ?>)'>
                  Editar
                </button>
                <form method="post" style="display:inline;">
                  <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                  <input type="hidden" name="fr_action" value="send_now_toot">
                  <input type="hidden" name="toot_id" value="<?= htmlspecialchars($q['id']) ?>">
                  <button type="submit" class="btn btn-primary btn-sm">Enviar ahora</button>
                </form>
                <form method="post" style="display:inline;" onsubmit="return confirm('¿Borrar este toot programado?');">
                  <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                  <input type="hidden" name="fr_action" value="delete_toot">
                  <input type="hidden" name="toot_id" value="<?= htmlspecialchars($q['id']) ?>">
                  <button type="submit" class="btn btn-danger btn-sm">Borrar</button>
                </form>
              </td>
            </tr>
          <?php endforeach; ?>
        </tbody>
      </table>
    </div>
  <?php endif; ?>
</div>

<!-- Historial -->
<?php if (!empty($historyQueue)): ?>
<div class="card">
  <div class="card-header" style="display:flex;justify-content:space-between;align-items:center;gap:1rem;flex-wrap:wrap;">
    <div>
      <div class="card-title">Historial de envíos (<?= count($historyQueue) ?>)</div>
      <div class="card-subtitle">Últimos toots enviados o fallidos.</div>
    </div>
    <form method="post" style="margin:0;" onsubmit="return confirm('¿Limpiar todo el historial?');">
      <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
      <input type="hidden" name="fr_action" value="clear_history">
      <button type="submit" class="btn btn-secondary btn-sm">Limpiar historial</button>
    </form>
  </div>
  <div style="overflow-x:auto;">
    <table class="table" style="width:100%;border-collapse:collapse;font-size:0.86rem;">
      <thead>
        <tr>
          <th style="text-align:left;padding:8px 10px;">Fecha de envío</th>
          <th style="text-align:left;padding:8px 10px;">Artículo</th>
          <th style="text-align:left;padding:8px 10px;">Estado</th>
          <th style="text-align:right;padding:8px 10px;">Acciones</th>
        </tr>
      </thead>
      <tbody>
        <?php foreach (array_slice($historyQueue, 0, 50) as $h): ?>
          <tr style="border-top:1px solid var(--border);">
            <td style="padding:8px 10px;white-space:nowrap;"><?= htmlspecialchars($h['sent_at'] ?: $h['scheduled_at']) ?></td>
            <td style="padding:8px 10px;"><?= htmlspecialchars($h['title'] ?: $h['slug']) ?></td>
            <td style="padding:8px 10px;">
              <?php if (($h['status'] ?? '') === 'sent'): ?>
                <span style="color:#34d399;font-weight:600;">Enviado</span>
                <?php if (!empty($h['toot_url'])): ?>
                  — <a href="<?= htmlspecialchars($h['toot_url']) ?>" target="_blank" style="color:var(--accent);">Ver toot</a>
                <?php endif; ?>
              <?php else: ?>
                <span style="color:#f87171;font-weight:600;">Fallido:</span> <?= htmlspecialchars($h['error'] ?? '') ?>
              <?php endif; ?>
            </td>
            <td style="padding:8px 10px;text-align:right;white-space:nowrap;">
              <?php if (($h['status'] ?? '') === 'failed'): ?>
                <form method="post" style="display:inline;">
                  <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                  <input type="hidden" name="fr_action" value="send_now_toot">
                  <input type="hidden" name="toot_id" value="<?= htmlspecialchars($h['id']) ?>">
                  <button type="submit" class="btn btn-secondary btn-sm">Reintentar</button>
                </form>
              <?php endif; ?>
              <form method="post" style="display:inline;">
                <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
                <input type="hidden" name="fr_action" value="delete_toot">
                <input type="hidden" name="toot_id" value="<?= htmlspecialchars($h['id']) ?>">
                <button type="submit" class="btn btn-danger btn-sm">Borrar</button>
              </form>
            </td>
          </tr>
        <?php endforeach; ?>
      </tbody>
    </table>
  </div>
</div>
<?php endif; ?>

<!-- Modal: Editar toot programado -->
<div id="fr-edit-toot-modal" style="display:none;position:fixed;inset:0;background:rgba(0,0,0,0.65);z-index:3000;align-items:center;justify-content:center;padding:1rem;"
     onclick="if(event.target === this) frCloseEditToot()">
  <div class="card" style="max-width:480px;width:100%;margin:0;padding:1.4rem;box-shadow:0 8px 32px rgba(0,0,0,0.5);">
    <div class="card-header" style="margin-bottom:1rem;">
      <div class="card-title">Editar toot programado</div>
    </div>
    <form method="post" style="display:flex;flex-direction:column;gap:1rem;">
      <input type="hidden" name="csrf_token" value="<?= htmlspecialchars(generate_csrf()) ?>">
      <input type="hidden" name="fr_action" value="edit_toot">
      <input type="hidden" name="toot_id" id="fr_edit_toot_id" value="">

      <div class="form-group">
        <label for="fr_edit_toot_dt">Fecha y hora programada</label>
        <input type="datetime-local" id="fr_edit_toot_dt" name="scheduled_at" class="form-control" required>
      </div>

      <div class="form-group">
        <label for="fr_edit_toot_slug">Artículo</label>
        <select id="fr_edit_toot_slug" name="slug" class="form-control">
          <?php foreach ($publishedArticles as $art): ?>
            <option value="<?= htmlspecialchars($art['slug']) ?>"><?= htmlspecialchars(($art['title'] ?? $art['slug']) . ' (' . substr((string)($art['created_at'] ?? ''), 0, 10) . ')') ?></option>
          <?php endforeach; ?>
        </select>
      </div>

      <div style="display:flex;justify-content:flex-end;gap:8px;">
        <button type="button" class="btn btn-secondary" onclick="frCloseEditToot()">Cancelar</button>
        <button type="submit" class="btn btn-primary">Guardar cambios</button>
      </div>
    </form>
  </div>
</div>

<script>
function frToggleRangeFields() {
  var mode = document.getElementById('fr_date_range_mode').value;
  document.getElementById('fr_rel_fields').style.display = (mode === 'last' || mode === 'older_than') ? 'flex' : 'none';
  document.getElementById('fr_abs_fields').style.display = (mode === 'between') ? 'flex' : 'none';
}
function frToggleTimeFields() {
  var mode = document.getElementById('fr_time_mode').value;
  document.getElementById('fr_fixed_fields').style.display = (mode === 'fixed') ? 'block' : 'none';
  document.getElementById('fr_random_fields').style.display = (mode === 'random') ? 'flex' : 'none';
}
function frOpenEditToot(id, dt, slug) {
  document.getElementById('fr_edit_toot_id').value = id;
  document.getElementById('fr_edit_toot_dt').value = dt;
  var sel = document.getElementById('fr_edit_toot_slug');
  if (sel) sel.value = slug;
  document.getElementById('fr-edit-toot-modal').style.display = 'flex';
}
function frCloseEditToot() {
  document.getElementById('fr-edit-toot-modal').style.display = 'none';
}
frToggleRangeFields();
frToggleTimeFields();
</script>
