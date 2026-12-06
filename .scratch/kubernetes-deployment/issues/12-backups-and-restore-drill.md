# 12: Backups to Garage and a restore drill

**What to build:** both CNPG clusters archive WAL and take scheduled base backups to Garage, and a nightly CronJob dumps each `apps-db` database. A written, timed restore drill proves both. Spec: `../spec.md` ("Testing Decisions", user story 7); ADR-0023.

**Blocked by:** 10, 11

**Status:** ready-for-human (the drill is the user's to run and sign off)

- [ ] CNPG barman-cloud plugin configured for Garage (S3 endpoint, path-style, region) for `zitadel-db` and `apps-db`, each under its own prefix; retention 30 days
- [ ] A nightly `pg_dump -Fc` CronJob per `apps-db` database to Garage, keeping 30 days
- [ ] Alert when a backup or dump fails (through Prometheus to ntfy, or Flux events)
- [ ] Drill 1: point-in-time recovery of `apps-db` into a scratch cluster; check the app's data
- [ ] Drill 2: restore only `wallet_accountant` from its dump into a scratch database
- [ ] Runbook: both procedures with their timings, the quarterly reminder, and the caveat that Garage replicates deletions

## Comments

**Implementer (2026-12-06).** The code is mumia/shire-deploy#43 (branch `backups-to-garage`); this repo moves `lint-chart`'s CRD catalog to the same commit. Decided with the user: alerts go through **Alertmanager** (Flux events can't see CNPG backups or CronJobs), and the drills are run together against production after the merge. Nothing has been applied, and the four new Secrets are still templates.

- **Plugin:** `plugin-barman-cloud` chart 0.9.0 (v0.16.0) in `cnpg-system`, after cert-manager and the operator (`platform/barman-cloud`; Flux Kustomization `barman-cloud`, which `apps-db` and `zitadel` now depend on).
- **Clusters:** each has its own bucket (`cnpg-apps-db`, `cnpg-zitadel-db`; the prefix is the server name), an ObjectStore with `retentionPolicy: 30d`, `s3AddressingStyle: path` and the region from its Secret (Garage checks `s3_region` in every signature), and a ScheduledBackup at 02:00 and 02:30 UTC with `immediate: true`. Production-only components in the env repo's `clusters/prod/backups/{apps-db,zitadel-db}` patch the Cluster with the plugin (`isWALArchiver`) and the scrape annotations. `GARAGE_S3_ENDPOINT` is substituted in `platform.yaml`.
- **Dumps:** `CronJob pg-dump-wallet-accountant` at 03:00 UTC in `databases`, from the prod tenant component. `pg_dump -Fc` runs as `wa_owner` in PostgreSQL's image, since BYPASSRLS is what lets it dump tables with forced RLS. Then `alpine/k8s`, already pinned, uploads with the AWS CLI and prunes past 30 days, but only after that night's upload succeeds, so a job that stops running never empties the bucket. Adding a tenant means adding its CronJob, and `check.sh` fails if a database on `apps-db` has none.
- **Alerts:** production turns on Alertmanager (no persistence) and kube-state-metrics (only `cronjobs`, `jobs`). They post to the existing ntfy topic through `url_file` from the Secret `monitoring/alertmanager-ntfy`, with ntfy's built-in `alertmanager` template (`X-Template: alertmanager`). The rules are `WALArchivingFailing`, `BaseBackupFailed`, `BaseBackupTooOld` (26h), `BackupMetricsMissing`, `PgDumpFailed` (a failed Job younger than a day) and `PgDumpStale` (26h). The plugin's metric names (`barman_cloud_cloudnative_pg_io_*`) are read from its binary, not from documentation. `BackupMetricsMissing` fires if they're wrong.
- **Validation:** `clusters/prod/check.sh` is green (71 checks). It now adds the backup wiring, `promtool check rules` and `promtool test rules` (`alerting/rules-test.yaml`), `amtool check-config`, a sample alert through ntfy, and `backups/apps-db/check-pg-dump.sh`. That last one runs both scripts in their images against PostgreSQL 19 and Garage v2.5.0 in Docker (it was red first on the dump count). Three mutations each failed the check. `infra/check.sh`, `make images-lock-check` and `make renovate-check` against the branch, and `make lint-chart` here, are all green.
- **Runbook:** the env repo's `runbooks/restore-postgresql.md` has both drills, a real one-database restore (suspend, restore beside, rename), and a real whole-cluster recovery in place. The latter recovers from the old server name and archives under a new one, because the plugin won't archive into a non-empty prefix. The timings and the drill log come from the first drill.

**For the user:**

1. Seal the four templates on the PR branch (`clusters/prod/secrets/seal.sh`, then `REQUIRE_ENCRYPTED=1 clusters/prod/check.sh`), then merge mumia/shire-deploy#43. Each PostgreSQL instance restarts once, for the sidecar and annotations.
2. With the agent: check the first base backups, the WAL archiving, the metric names and a test alert, then run drill 1 and drill 2 and write their timings into the runbook.
3. A quarterly reminder for the drills (the runbook's drill log says the next is due by 2027-03-31).
