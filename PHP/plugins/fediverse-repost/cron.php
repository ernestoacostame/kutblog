#!/usr/bin/env php
<?php
// plugins/fediverse-repost/cron.php
// Ejecuta este worker vía Cron para enviar los toots programados a la hora exacta:
// * * * * * php /ruta/a/KutBlog/plugins/fediverse-repost/cron.php > /dev/null 2>&1

require_once dirname(__DIR__, 2) . '/core/config.php';

if (!cms_plugin_is_active('fediverse-repost')) {
    exit("El plugin Fediverso (Republicar Artículos) no está activo.\n");
}

require_once __DIR__ . '/fediverse-repost.php';

$res = fr_run_due_queue(10);
if ($res['generated'] > 0 || $res['sent'] > 0 || $res['failed'] > 0) {
    echo sprintf(
        "[%s] Generados: %d | Enviados: %d | Fallidos: %d\n",
        date('Y-m-d H:i:s'),
        $res['generated'],
        $res['sent'],
        $res['failed']
    );
}
