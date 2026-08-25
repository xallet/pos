<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'load_placements', static function (Blueprint $table): void {
            $table->text('load_id')->primary();
            $table->text('pocket_id')->default('');
            $table->text('service_id');
            $table->text('entity_id');
            $table->text('target_node_id');
            $table->text('guest_computer_id')->default('');
            $table->text('package_id')->default('');
            $table->text('engine_id');
            $table->integer('revision');
            $table->text('status');
            $table->text('reason');
            $table->text('created_at');
            $table->text('updated_at');
        });
        xallet_add_column($schema, 'load_placements', 'guest_computer_id', static function (Blueprint $table): void {
            $table->text('guest_computer_id')->default('');
        });
        xallet_add_column($schema, 'load_placements', 'pocket_id', static function (Blueprint $table): void {
            $table->text('pocket_id')->default('');
        });
        xallet_add_column($schema, 'load_placements', 'package_id', static function (Blueprint $table): void {
            $table->text('package_id')->default('');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'load_placements');
    }
};
