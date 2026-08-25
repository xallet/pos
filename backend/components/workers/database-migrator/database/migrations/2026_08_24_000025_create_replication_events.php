<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'replication_events', static function (Blueprint $table): void {
            $table->increments('seq');
            $table->text('id')->unique();
            $table->text('origin_node_id');
            $table->text('entity_id');
            $table->text('kind');
            $table->text('resource_id');
            $table->binary('body');
            $table->text('occurred_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'replication_events');
    }
};
