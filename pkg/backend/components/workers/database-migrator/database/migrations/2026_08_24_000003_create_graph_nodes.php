<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        xallet_create_table($schema, 'graph_nodes', static function (Blueprint $table): void {
            $table->text('node_id')->primary();
            $table->text('body');
            $table->text('entity_id');
        });
    }

    public function down(): void
    {
        xallet_drop_table(xallet_connection()->getSchemaBuilder(), 'graph_nodes');
    }
};
