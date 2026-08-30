<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        xallet_create_table($schema, 'host_runtime_inventories', static function (Blueprint $table): void {
            $table->text('node_id')->primary();
            $table->text('entity_id');
            $table->text('environment')->default('{}');
            $table->text('engines');
            $table->text('packages')->default('[]');
            $table->text('workers')->default('[]');
            $table->text('containers')->default('[]');
            $table->text('packets')->default('[]');
            $table->text('relations')->default('[]');
            $table->text('installations')->default('[]');
            $table->text('display')->default('{}');
            $table->text('observed_at');
        });
        foreach ([
            'environment' => '{}',
            'packages' => '[]',
            'workers' => '[]',
            'containers' => '[]',
            'packets' => '[]',
            'relations' => '[]',
            'installations' => '[]',
            'display' => '{}',
        ] as $column => $default) {
            xallet_add_column($schema, 'host_runtime_inventories', $column, static function (Blueprint $table) use ($column, $default): void {
                $table->text($column)->default($default);
            });
        }
    }

    public function down(): void
    {
        xallet_drop_table(xallet_connection()->getSchemaBuilder(), 'host_runtime_inventories');
    }
};
