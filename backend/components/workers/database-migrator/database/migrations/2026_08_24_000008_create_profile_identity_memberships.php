<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'profile_identity_memberships', static function (Blueprint $table): void {
            $table->text('profile_id');
            $table->text('identity_id');
            $table->text('role');
            $table->text('created_at');
            $table->primary(['profile_id', 'identity_id']);
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'profile_identity_memberships');
    }
};
