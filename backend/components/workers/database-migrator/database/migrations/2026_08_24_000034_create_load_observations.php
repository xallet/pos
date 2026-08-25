<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'load_observations', static function (Blueprint $table): void {
            $table->text('load_id');
            $table->text('node_id');
            $table->text('pocket_id')->default('');
            $table->text('item_id')->default('');
            $table->text('kind')->default('');
            $table->text('service_id');
            $table->text('entity_id');
            $table->integer('placement_revision');
            $table->text('builder_package_id')->default('');
            $table->text('desired_status');
            $table->text('status');
            $table->text('message')->default('');
            $table->text('health');
            $table->integer('instance_count')->default(0);
            $table->text('process')->default('{}');
            $table->text('virtual_machine')->default('{}');
            $table->text('observed_at');
            $table->primary(['load_id', 'node_id']);
        });
        foreach ([
            'pocket_id' => '',
            'item_id' => '',
            'kind' => '',
            'builder_package_id' => '',
            'instance_count' => 0,
            'process' => '{}',
            'virtual_machine' => '{}',
        ] as $column => $default) {
            xallet_add_column($schema, 'load_observations', $column, static function (Blueprint $table) use ($column, $default): void {
                $blueprintColumn = is_int($default) ? $table->integer($column) : $table->text($column);
                $blueprintColumn->default($default);
            });
        }
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'load_observations');
    }
};
