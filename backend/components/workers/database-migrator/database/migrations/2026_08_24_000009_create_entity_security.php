<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'entity_security', static function (Blueprint $table): void {
            $table->text('entity_id')->primary();
            $table->binary('passphrase_salt');
            $table->binary('passphrase_verifier');
            $table->binary('recovery_secret_hash');
            $table->binary('recovery_secret_cipher');
            $table->binary('recovery_secret_nonce');
            $table->integer('kdf_iterations');
            $table->text('created_at');
            $table->text('updated_at');
        });
        xallet_add_column($schema, 'entity_security', 'recovery_secret_cipher', static function (Blueprint $table): void {
            $table->binary('recovery_secret_cipher')->default('');
        });
        xallet_add_column($schema, 'entity_security', 'recovery_secret_nonce', static function (Blueprint $table): void {
            $table->binary('recovery_secret_nonce')->default('');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'entity_security');
    }
};
