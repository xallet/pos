<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        xallet_add_column($schema, 'load_observations', 'builder_package_id', static function (Blueprint $table): void {
            $table->text('builder_package_id')->default('');
        });
    }

    public function down(): void
    {
        $schema = $this->getConnection()->getSchemaBuilder();
        if ($schema->hasColumn('load_observations', 'builder_package_id')) {
            $schema->table('load_observations', static function (Blueprint $table): void {
                $table->dropColumn('builder_package_id');
            });
        }
    }
};
