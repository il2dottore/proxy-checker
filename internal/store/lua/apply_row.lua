-- Stores a result row and updates the counters, guarded by the run number.
--
-- The first row of an item in a run counts it as checked (and alive when it
-- is). A row with stage "done" counts it as finalized (and rated when it has
-- a score); later rows for a finalized item are dropped, so a redelivered
-- item never counts twice. The row is published after it is stored. When the
-- last item is finalized the check becomes done, leaves the active set and a
-- done event follows the row on the channel.
--
-- KEYS: 1 meta hash, 2 rows hash, 3 stages hash, 4 items hash, 5 active set
-- ARGV: 1 now (ms), 2 run, 3 item id, 4 stage, 5 alive (1/0),
--       6 scored (1/0), 7 row JSON, 8 events channel, 9 check id
-- Returns {1, meta} when stored, {0, meta} when dropped, {0} when the check is
-- gone or expired.
local now = tonumber(ARGV[1])
local st = redis.call('HMGET', KEYS[1], 'status', 'expiresAt', 'run', 'total')
if not st[1] then
  return {0}
end
local expires = tonumber(st[2])
if now >= expires then
  return {0}
end
if st[1] ~= 'running' or tonumber(st[3]) ~= tonumber(ARGV[2]) then
  return {0, redis.call('HGETALL', KEYS[1])}
end
local item, stage = ARGV[3], ARGV[4]
if redis.call('HEXISTS', KEYS[4], item) == 0 then
  return {0, redis.call('HGETALL', KEYS[1])}
end
local prev = redis.call('HGET', KEYS[3], item)
if prev == 'done' then
  return {0, redis.call('HGETALL', KEYS[1])}
end

if not prev then
  redis.call('HINCRBY', KEYS[1], 'checked', 1)
  if ARGV[5] == '1' then
    redis.call('HINCRBY', KEYS[1], 'alive', 1)
  end
end
local finalized = -1
if stage == 'done' then
  finalized = redis.call('HINCRBY', KEYS[1], 'finalized', 1)
  if ARGV[6] == '1' then
    redis.call('HINCRBY', KEYS[1], 'rated', 1)
  end
end
redis.call('HSET', KEYS[2], item, ARGV[7])
redis.call('HSET', KEYS[3], item, stage)
redis.call('PEXPIREAT', KEYS[2], expires)
redis.call('PEXPIREAT', KEYS[3], expires)
redis.call('PUBLISH', ARGV[8], ARGV[7])

if finalized >= tonumber(st[4]) then
  redis.call('HSET', KEYS[1], 'status', 'done')
  redis.call('SREM', KEYS[5], ARGV[9])
  redis.call('PUBLISH', ARGV[8], '{"type":"done"}')
end
return {1, redis.call('HGETALL', KEYS[1])}
