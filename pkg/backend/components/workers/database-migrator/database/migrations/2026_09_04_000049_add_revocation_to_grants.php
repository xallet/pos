<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        xallet_add_column($schema, 'grants', 'revoked_at', static function (Blueprint $table): void {
            $table->text('revoked_at')->nullable();
        });
        xallet_add_column($schema, 'load_grants', 'revoked_at', static function (Blueprint $table): void {
            $table->text('revoked_at')->nullable();
        });
    }

    public function down(): void
    {
        $schema = xallet_connection()->getSchemaBuilder();
        foreach (['grants', 'load_grants'] as $tableName) {
            if ($schema->hasTable($tableName) && $schema->hasColumn($tableName, 'revoked_at')) {
                $schema->table($tableName, static function (Blueprint $table): void {
                    $table->dropColumn('revoked_at');
                });
            }
        }
    }
};
