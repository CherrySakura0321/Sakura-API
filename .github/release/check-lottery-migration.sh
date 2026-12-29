#!/usr/bin/env bash
set -euo pipefail

candidate=$(realpath "$1")
version=$2
previous_version=v1.4.0
previous_image=ghcr.io/cherrysakura0321/sakura-api:v1.4.0@sha256:ec8df06fcef7ca2a5e05a97c61bc787006f153dda8df39c09947da44cc637595
beta_version=v1.4.1-beta.1
beta_image=ghcr.io/cherrysakura0321/sakura-api:v1.4.1-beta.1@sha256:647a668f746439a81bb8cd8627537b42a4796ba53bf91f3957cd20644248de20
scratch=$(mktemp -d)
port=30191
previous_container=
beta_container=
postgres_container=
mysql_container=
gateway_pid=

cleanup() {
  if [[ -n "$gateway_pid" ]]; then
    kill "$gateway_pid" 2>/dev/null || true
    wait "$gateway_pid" 2>/dev/null || true
  fi
  for container in "$previous_container" "$beta_container" "$postgres_container" "$mysql_container"; do
    if [[ -n "$container" ]]; then
      docker rm -fv "$container" >/dev/null 2>&1 || true
    fi
  done
  rm -rf -- "$scratch"
}
trap cleanup EXIT

previous_container=$(docker create "$previous_image")
docker cp "$previous_container:/sakura-api" "$scratch/stable"
beta_container=$(docker create "$beta_image")
docker cp "$beta_container:/sakura-api" "$scratch/beta"
postgres_container=$(docker run -d -p 127.0.0.1::5432 -e POSTGRES_PASSWORD=lottery-fixture postgres:15)
mysql_container=$(docker run -d -p 127.0.0.1::3306 -e MYSQL_ROOT_PASSWORD=lottery-fixture -e MYSQL_ROOT_HOST=% mysql:5.7.44)

postgres_sql() {
  docker exec "$postgres_container" psql -XqAt -v ON_ERROR_STOP=1 -U postgres -d "$1" -c "$2"
}

mysql_sql() {
  docker exec -e MYSQL_PWD=lottery-fixture "$mysql_container" mysql -h 127.0.0.1 -u root -N -B "$@"
}

wait_for_database() {
  for _ in {1..40}; do
    if "$@" >/dev/null 2>&1; then return; fi
    sleep 2
  done
  "$@"
}

wait_for_database docker exec "$postgres_container" pg_isready -h 127.0.0.1 -U postgres
wait_for_database mysql_sql -e 'select 1'
postgres_address=$(docker port "$postgres_container" 5432/tcp)
mysql_address=$(docker port "$mysql_container" 3306/tcp)

for database in lottery_fresh lottery_upgrade lottery_beta; do
  postgres_sql postgres "create database $database"
  mysql_sql -e "create database $database character set utf8mb4 collate utf8mb4_unicode_ci"
done

TEST_POSTGRES_DSN="postgres://postgres:lottery-fixture@$postgres_address/lottery_upgrade?sslmode=disable" \
  TEST_MYSQL_DSN="root:lottery-fixture@tcp($mysql_address)/lottery_upgrade?parseTime=true" \
  go test -v -count=1 -timeout=2m ./model -run '^TestLotteryStockAndDailyLimit$'

sql() {
  case "$dialect" in
    postgres) postgres_sql "$database" "$1" ;;
    mysql) mysql_sql -D "$database" -e "$1" ;;
    sqlite)
      python3 - "$scratch/$database.sqlite" "$1" <<'PY'
import sqlite3
import sys

with sqlite3.connect(sys.argv[1]) as db:
    for row in db.execute(sys.argv[2]):
        print(*row)
PY
      ;;
  esac
}

expect_sql() {
  local actual
  actual=$(sql "$2")
  if [[ "$actual" != "$1" ]]; then
    printf '%s/%s: expected %s, got %s (%s)\n' "$dialect" "$database" "$1" "$actual" "$2" >&2
    return 1
  fi
}

start_and_stop() {
  local binary=$1 expected=$2 dsn= exit_status=0
  case "$dialect" in
    postgres) dsn="postgres://postgres:lottery-fixture@$postgres_address/$database?sslmode=disable" ;;
    mysql) dsn="root:lottery-fixture@tcp($mysql_address)/$database?parseTime=true" ;;
  esac
  printf '%s/%s: starting %s\n' "$dialect" "$database" "$expected"
  # The packaging job's VERSION would override the version embedded in the old binary.
  env -u VERSION SQL_DSN="$dsn" LOG_SQL_DSN= REDIS_CONN_STRING= SQLITE_PATH="$scratch/$database.sqlite" HOST=127.0.0.1 PORT="$port" \
    "$binary" --log-dir "$scratch/logs" >"$scratch/gateway.log" 2>&1 &
  gateway_pid=$!
  if ! curl -fsS --retry 20 --retry-all-errors --retry-delay 1 --max-time 3 \
      "http://127.0.0.1:$port/api/status" | jq -e --arg version "$expected" '.success and (.data.version == $version)' >/dev/null; then
    tail -80 "$scratch/gateway.log" >&2
    return 1
  fi
  kill "$gateway_pid"
  wait "$gateway_pid" || exit_status=$?
  gateway_pid=
  if [[ "$exit_status" != 0 && "$exit_status" != 143 ]]; then
    tail -80 "$scratch/gateway.log" >&2
    return "$exit_status"
  fi
}

check_closed() {
  expect_sql 0 'select count(*) from lottery_states where enabled or active_version <> 0 or pending_version <> 0'
  expect_sql 0 'select count(*) from lottery_versions'
}

check_indexes() {
  local names="('idx_lottery_user_day', 'idx_lottery_stock', 'idx_lottery_day_activity')"
  case "$dialect" in
    postgres) expect_sql 3 "select count(*) from pg_indexes where schemaname = 'public' and tablename = 'lottery_draws' and indexname in $names" ;;
    mysql) expect_sql 3 "select count(distinct index_name) from information_schema.statistics where table_schema = database() and table_name = 'lottery_draws' and index_name in $names" ;;
    sqlite) expect_sql 3 "select count(*) from sqlite_master where type = 'index' and tbl_name = 'lottery_draws' and name in $names" ;;
  esac
}

check_preserved() {
  expect_sql 1337 "select quota from users where id = 42 and username = 'migration-user'"
  expect_sql 1 "select count(*) from subscription_plans where id = 42 and title = 'Migration plan' and price_amount = 1"
  expect_sql 27 "select amount_used from user_subscriptions where id = 42 and user_id = 42 and plan_id = 42 and source = 'order'"
}

for dialect in sqlite mysql postgres; do
  database=lottery_fresh
  for _ in 1 2; do
    start_and_stop "$candidate" "$version"
    check_closed
    expect_sql 0 'select count(*) from lottery_draws'
  done
  check_indexes

  database=lottery_upgrade
  start_and_stop "$scratch/stable" "$previous_version"
  sql "insert into users (id,username,password,aff_code,quota) values (42,'migration-user','','migration',1337)"
  sql "insert into subscription_plans (id,title,price_amount) values (42,'Migration plan',1)"
  sql "insert into user_subscriptions (id,user_id,plan_id,source,status,amount_used) values (42,42,42,'order','cancelled',27)"
  start_and_stop "$candidate" "$version"
  check_closed
  expect_sql 0 'select count(*) from lottery_draws'
  draw="insert into lottery_draws (user_id,day,pool_id,activity,prize_id) values (42,'2000-01-01','fixture','fixture','fixture')"
  sql "$draw"

  start_and_stop "$candidate" "$version"
  check_closed
  check_indexes
  check_preserved
  if sql "$draw" >/dev/null 2>&1; then
    printf '%s: duplicate draw for the same day was accepted\n' "$dialect" >&2
    exit 1
  fi

  start_and_stop "$scratch/stable" "$previous_version"
  check_closed
  check_preserved
  expect_sql 1 'select count(*) from lottery_draws where user_id = 42'
  printf '%s: fresh startup, upgrade from %s, and rollback passed\n' "$dialect" "$previous_version"

  database=lottery_beta
  start_and_stop "$scratch/beta" "$beta_version"
  config='{"default_pool":"fixture","pools":[{"id":"fixture","name":"Pool","fallback":"miss","prizes":[{"id":"win","name":"Win","kind":"balance","weight":1000000,"daily_limit":2,"quota":25},{"id":"miss","name":"Miss","kind":"none","weight":0}]}]}'
  sql "insert into lottery_versions (id,action,config) values (1,'settings','$config')"
  sql "insert into lottery_states (id,revision,enabled,active_version,pending_version,manual_pool,manual_until,manual_activity) values (1,3,true,1,0,'fixture',2000000000,3)"
  reward='{"kind":"balance","quota":25}'
  sql "insert into lottery_draws (user_id,day,pool_id,activity,prize_id,reserved,status,reward,balance) values (42,'2000-01-01','fixture','fixture','win',true,'sent','$reward',25),(43,'2000-01-01','fixture','fixture','win',true,'pending','$reward',0)"
  for phase in upgrade restart rollback; do
    if [[ "$phase" == rollback ]]; then
      start_and_stop "$scratch/beta" "$beta_version"
    else
      start_and_stop "$candidate" "$version"
    fi
    check_indexes
    expect_sql 1 "select count(*) from lottery_states where id=1 and enabled and revision=3 and active_version=1 and manual_pool='fixture' and manual_until=2000000000 and manual_activity=3"
    expect_sql 1 "select count(*) from lottery_versions where id=1 and config='$config'"
    expect_sql 2 "select count(*) from lottery_draws where reserved and pool_id='fixture' and prize_id='win' and reward='$reward'"
    expect_sql 1 "select count(*) from lottery_draws where user_id=42 and status='sent' and balance=25"
    expect_sql 1 "select count(*) from lottery_draws where user_id=43 and status='pending' and balance=0"
    if sql "$draw" >/dev/null 2>&1; then
      printf '%s: duplicate draw after %s was accepted\n' "$dialect" "$phase" >&2
      exit 1
    fi
  done
  printf '%s: upgrade from %s with existing draws, restart and rollback passed\n' "$dialect" "$beta_version"
done
