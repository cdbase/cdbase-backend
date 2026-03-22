#!/bin/sh

set -e

echo "Initializing database..."

echo "PostgreSQL is ready - running initial setup..."

if [ -d "/docker-entrypoint-initdb.d/migrations" ]; then
  for migration in /docker-entrypoint-initdb.d/migrations/*.sql; do
    echo "Applying migration: $(basename "$migration")"

	# dbmate-style migrations contain both "-- migrate:up" and "-- migrate:down".
	# When initializing a fresh database we must apply ONLY the "up" section.
	if grep -q "^-- migrate:up" "$migration"; then
		awk '
			/^-- migrate:up/ { in_up=1; next }
			/^-- migrate:down/ { in_up=0 }
			in_up { print }
		' "$migration" | psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"
	else
		psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -f "$migration"
	fi
  done
fi

echo "Database initialization completed!"
