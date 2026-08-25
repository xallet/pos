<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'entity_seeds', static function (Blueprint $table): void {
            $table->text('entity_id')->primary();
            $table->text('schema');
            $table->text('word_encoding');
            $table->integer('word_count');
            $table->text('derivation');
            $table->text('entity_public_key');
            $table->text('owner_public_key');
            $table->text('fingerprint');
            $table->text('created_at');
            $table->text('updated_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'entity_seeds');
    }
};
