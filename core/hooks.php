<?php
/**
 * Sistema ligero de hooks y filtros para plugins de KutBlog.
 */
defined('ROOT_PATH') || exit;

function &cms_hooks_registry(): array {
    static $hooks = [];
    return $hooks;
}

function cms_add_hook(string $hook, callable $callback, int $priority = 10): void {
    $hooks = &cms_hooks_registry();
    $hooks[$hook][$priority][] = $callback;
}

function cms_do_action(string $hook, mixed ...$args): void {
    $hooks = &cms_hooks_registry();
    if (empty($hooks[$hook])) {
        return;
    }
    ksort($hooks[$hook]);
    foreach ($hooks[$hook] as $callbacks) {
        foreach ($callbacks as $cb) {
            $cb(...$args);
        }
    }
}

function cms_apply_filters(string $hook, mixed $value, mixed ...$args): mixed {
    $hooks = &cms_hooks_registry();
    if (empty($hooks[$hook])) {
        return $value;
    }
    ksort($hooks[$hook]);
    foreach ($hooks[$hook] as $callbacks) {
        foreach ($callbacks as $cb) {
            $value = $cb($value, ...$args);
        }
    }
    return $value;
}
