-- Records that a run's items were enqueued, unless a newer run has begun.
--
-- KEYS: 1 meta hash
-- ARGV: 1 run
-- Returns 1 when recorded, 0 otherwise.
local run = redis.call('HGET', KEYS[1], 'run')
if not run or tonumber(run) ~= tonumber(ARGV[1]) then
  return 0
end
redis.call('HSET', KEYS[1], 'enqueued', ARGV[1])
return 1
