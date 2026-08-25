<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'resource_versions', static function (Blueprint $table): void {
            $table->text('kind');
            $table->text('resource_id');
            $table->text('occurred_at');
            $table->text('origin_node_id');
            $table->primary(['kind', 'resource_id']);
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'resource_versions');
    }
};
