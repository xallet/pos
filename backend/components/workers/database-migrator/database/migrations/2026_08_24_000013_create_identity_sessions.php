<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'identity_sessions', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('identity_id');
            $table->binary('token_hash')->unique();
            $table->text('expires_at');
            $table->text('created_at');
            $table->text('last_used_at');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'identity_sessions');
    }
};
