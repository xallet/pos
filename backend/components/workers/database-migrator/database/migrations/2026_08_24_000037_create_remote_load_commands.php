<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'remote_load_commands', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('source_node_id');
            $table->text('target_node_id');
            $table->text('load_id')->default('');
            $table->text('guest_computer_id')->default('');
            $table->text('pocket_id')->default('');
            $table->text('service_id');
            $table->text('package_id')->default('');
            $table->text('engine_id');
            $table->integer('placement_revision');
            $table->text('desired_status');
            $table->text('approval_id')->default('');
            $table->text('idempotency_key')->unique();
            $table->text('status');
            $table->text('accepted_at');
        });
        foreach ([
            'approval_id' => '',
            'guest_computer_id' => '',
            'load_id' => '',
            'pocket_id' => '',
            'package_id' => '',
        ] as $column => $default) {
            xallet_add_column($schema, 'remote_load_commands', $column, static function (Blueprint $table) use ($column, $default): void {
                $table->text($column)->default($default);
            });
        }
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'remote_load_commands');
    }
};
