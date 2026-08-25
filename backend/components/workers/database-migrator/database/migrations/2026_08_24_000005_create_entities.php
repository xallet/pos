<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'entities', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('display_name');
            $table->text('coordinator_node_id')->default('');
            $table->text('status');
            $table->text('created_at');
            $table->text('updated_at');
        });
        xallet_add_column($schema, 'entities', 'coordinator_node_id', static function (Blueprint $table): void {
            $table->text('coordinator_node_id')->default('');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'entities');
    }
};
