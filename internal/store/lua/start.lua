-- Moves a pending check to running and returns the item ids to enqueue.
-- A running check whose current run was enqueued is left alone so that
-- starting twice is harmless; one whose enqueue never succeeded returns its
-- item ids again so the caller can retry.
--
-- KEYS: 1 meta hash, 2 order list
-- ARGV: 1 now (ms)
-- Returns {"ok", run, itemIDs, meta}, {"noop", meta} or {code} with code one
-- of notfound, expired, notdone, noitems.
local now = tonumber(ARGV[1])
local st = redis.call('HMGET', KEYS[1], 'status', 'expiresAt', 'total', 'run', 'enqueued')
if not st[1] then
  return {'notfound'}
end
if now >= tonumber(st[2]) then
  return {'expired'}
end
if st[1] == 'running' then
  if tonumber(st[5] or '0') == tonumber(st[4]) then
    return {'noop', redis.call('HGETALL', KEYS[1])}
  end
  return {'ok', tonumber(st[4]), redis.call('LRANGE', KEYS[2], 0, -1), redis.call('HGETALL', KEYS[1])}
end
if st[1] ~= 'pending' then
  return {'notdone'}
end
if tonumber(st[3]) == 0 then
  return {'noitems'}
end
redis.call('HSET', KEYS[1], 'status', 'running', 'startedAt', ARGV[1])
return {'ok', tonumber(st[4]), redis.call('LRANGE', KEYS[2], 0, -1), redis.call('HGETALL', KEYS[1])}
