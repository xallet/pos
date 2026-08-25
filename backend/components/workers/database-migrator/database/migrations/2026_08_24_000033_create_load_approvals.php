<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'load_approvals', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('grant_id');
            $table->text('load_id')->default('');
            $table->text('pocket_id')->default('');
            $table->text('service_id');
            $table->text('target_node_id');
            $table->integer('placement_revision');
            $table->text('action');
            $table->text('status');
            $table->text('requested_by_node_id');
            $table->text('approved_by_node_id')->default('');
            $table->text('created_at');
            $table->text('updated_at');
        });
        xallet_add_column($schema, 'load_approvals', 'load_id', static function (Blueprint $table): void {
            $table->text('load_id')->default('');
        });
        xallet_add_column($schema, 'load_approvals', 'pocket_id', static function (Blueprint $table): void {
            $table->text('pocket_id')->default('');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'load_approvals');
    }
};
