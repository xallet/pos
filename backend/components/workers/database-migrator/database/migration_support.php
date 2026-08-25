<?php

declare(strict_types=1);

use Illuminate\Database\Schema\Builder;

function xallet_create_table(Builder $schema, string $table, \Closure $definition): void
{
    if (!$schema->hasTable($table)) {
        $schema->create($table, $definition);
    }
}

function xallet_add_column(Builder $schema, string $table, string $column, \Closure $definition): void
{
    if ($schema->hasTable($table) && !$schema->hasColumn($table, $column)) {
        $schema->table($table, $definition);
    }
}

function xallet_drop_table(Builder $schema, string $table): void
{
    $schema->dropIfExists($table);
}
