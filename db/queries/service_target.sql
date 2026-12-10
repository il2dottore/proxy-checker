-- name: ListEnabledServiceTargets :many
SELECT code, display_name, probe_url, marker, sort
FROM service_target
WHERE enabled
ORDER BY sort, code;
