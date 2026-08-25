<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'package_observation_grants', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('package_id');
            $table->text('node_id')->default('');
            $table->boolean('allow_details')->default(true);
            $table->boolean('enabled')->default(true);
            $table->text('created_at');
            $table->text('updated_at');
            $table->unique(['entity_id', 'package_id', 'node_id']);
        });
        xallet_create_table($schema, 'external_runtime_observations', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('node_id');
            $table->text('package_id');
            $table->text('payload');
            $table->text('observed_at');
            $table->text('updated_at');
        });
    }

    public function down(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_drop_table($schema, 'external_runtime_observations');
        xallet_drop_table($schema, 'package_observation_grants');
    }
};
