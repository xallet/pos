<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;

require_once __DIR__ . '/../migration_support.php';

return new class extends Migration {
    public function up(): void
    {
        xallet_create_table($this->getConnection()->getSchemaBuilder(), 'browser_inbox_commands', static function (Blueprint $table): void {
            $table->text('id')->primary();
            $table->text('pocket_id');
            $table->text('item_id');
            $table->text('load_id');
            $table->text('context_id');
            $table->text('link_node_id');
            $table->text('capability');
            $table->text('payload')->default('{}');
            $table->text('status');
            $table->text('expires_at');
            $table->text('result')->default('');
            $table->text('created_at');
            $table->text('updated_at');
            $table->text('completed_at')->nullable();
        });
    }

    public function down(): void
    {
        xallet_drop_table($this->getConnection()->getSchemaBuilder(), 'browser_inbox_commands');
    }
};
