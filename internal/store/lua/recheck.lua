-- Re-runs a finished check in place: bumps the run, clears the stored rows
-- and counters, announces the reset and returns every item id to enqueue.
-- The expiry is not extended. A running check whose current run was never
-- enqueued returns its item ids again, without a new run, so the caller can
-- retry a failed enqueue.
--
-- KEYS: 1 meta hash, 2 rows hash, 3 stages hash, 4 order list
-- ARGV: 1 now (ms), 2 events channel
-- Returns {"ok", run, itemIDs, meta} or {code} with code one of notfound,
-- expired, notdone.
local now = tonumber(ARGV[1])
local st = redis.call('HMGET', KEYS[1], 'status', 'expiresAt', 'run', 'enqueued')
if not st[1] then
  return {'notfound'}
end
if now >= tonumber(st[2]) then
  return {'expired'}
end
if st[1] == 'running' and tonumber(st[4] or '0') ~= tonumber(st[3]) then
  return {'ok', tonumber(st[3]), redis.call('LRANGE', KEYS[4], 0, -1), redis.call('HGETALL', KEYS[1])}
end
if st[1] ~= 'done' then
  return {'notdone'}
end
local run = redis.call('HINCRBY', KEYS[1], 'run', 1)
redis.call('DEL', KEYS[2], KEYS[3])
redis.call('HSET', KEYS[1], 'status', 'running', 'startedAt', ARGV[1],
  'checked', 0, 'alive', 0, 'rated', 0, 'finalized', 0)
redis.call('PUBLISH', ARGV[2], '{"type":"reset","run":' .. run .. '}')
return {'ok', run, redis.call('LRANGE', KEYS[4], 0, -1), redis.call('HGETALL', KEYS[1])}
