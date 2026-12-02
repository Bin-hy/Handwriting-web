#!/bin/sh
set -eu

mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
CREATE DATABASE IF NOT EXISTS handwriting CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'handwriting'@'%' IDENTIFIED BY '$MYSQL_APP_PASSWORD';
GRANT ALL PRIVILEGES ON license.* TO 'handwriting'@'%';
GRANT ALL PRIVILEGES ON handwriting.* TO 'handwriting'@'%';
FLUSH PRIVILEGES;
SQL
