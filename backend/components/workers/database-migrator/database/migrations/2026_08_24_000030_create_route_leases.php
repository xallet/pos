<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'route_leases', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('pocket_id');
            $table->text('route_key');
            $table->text('source_node_id');
            $table->text('target_node_id');
            $table->text('network')->default('');
            $table->text('from_service');
            $table->text('to_service');
            $table->text('endpoint');
            $table->text('hostname')->default('');
            $table->text('protocol');
            $table->text('visibility')->default('');
            $table->integer('gateway_port')->default(0);
            $table->text('backend_ports')->default('[]');
            $table->integer('revision')->default(0);
            $table->text('status');
            $table->text('expires_at');
            $table->text('created_at');
            $table->text('updated_at');
            $table->unique(['pocket_id', 'route_key']);
        });
        xallet_add_column($schema, 'route_leases', 'hostname', static function (Blueprint $table): void {
            $table->text('hostname')->default('');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'route_leases');
    }
};
