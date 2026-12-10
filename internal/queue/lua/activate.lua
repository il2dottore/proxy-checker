-- Marks a check active once its items are queued, and expires the queue with
-- the check. A check that is gone, not running or on another run is left
-- inactive, so a late or retried enqueue never brings a finished check back.
--
-- KEYS: 1 meta hash, 2 queue stream, 3 active set
-- ARGV: 1 check id, 2 run
-- Returns 1 when the check was marked active, else 0.
local st = redis.call('HMGET', KEYS[1], 'status', 'expiresAt', 'run')
if not st[1] then
  redis.call('DEL', KEYS[2])
  return 0
end
redis.call('PEXPIREAT', KEYS[2], st[2])
if st[1] == 'running' and tonumber(st[3]) == tonumber(ARGV[2]) then
  redis.call('SADD', KEYS[3], ARGV[1])
  return 1
end
return 0
