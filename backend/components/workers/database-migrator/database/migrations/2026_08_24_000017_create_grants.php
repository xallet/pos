<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'grants', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('entity_id');
            $table->text('name');
            $table->text('account_link_id');
            $table->text('event_types');
            $table->text('allowed_fields');
            $table->text('approval');
            $table->integer('enabled');
            $table->text('created_at');
            $table->text('updated_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'grants');
    }
};
