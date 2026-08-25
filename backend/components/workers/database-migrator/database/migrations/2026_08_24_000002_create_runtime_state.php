<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_create_table($schema, 'runtime_state', static function (Blueprint $table): void {
            $table->text('k')->primary();
            $table->text('body');
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'runtime_state');
    }
};
