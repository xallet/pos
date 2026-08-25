<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'load_grants', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('name');
            $table->text('service_id');
            $table->text('target_node_id')->default('');
            $table->text('actions');
            $table->text('approval');
            $table->integer('enabled');
            $table->text('created_at');
            $table->text('updated_at');
            $table->text('load_id')->default('');
            $table->text('pocket_id')->default('');
        });
        xallet_add_column($schema, 'load_grants', 'load_id', static function (Blueprint $table): void {
            $table->text('load_id')->default('');
        });
        xallet_add_column($schema, 'load_grants', 'pocket_id', static function (Blueprint $table): void {
            $table->text('pocket_id')->default('');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'load_grants');
    }
};
