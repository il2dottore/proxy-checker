-- Adds proxies to a check, or creates the check first when metadata is given.
--
-- KEYS: 1 meta hash, 2 items hash, 3 order list, 4 dedupe set, 5 tombstone
-- ARGV: 1 now (ms), 2 expiresAt (ms, used on create), 3 skipped, 4 invalid,
--       5 cap, 6 tombstone TTL (ms), 7 number of metadata pairs (0 = add only),
--       then the metadata field/value pairs, then itemID, dedupeMAC, itemJSON
--       triples.
-- Returns {"ok", accepted, skipped} or {code} with code one of
-- exists, notfound, expired, started.
local now = tonumber(ARGV[1])
local skipped = tonumber(ARGV[3])
local invalid = tonumber(ARGV[4])
local cap = tonumber(ARGV[5])
local nmeta = tonumber(ARGV[7])
local i = 8
local expires

if nmeta > 0 then
  if redis.call('EXISTS', KEYS[1]) == 1 then
    return {'exists'}
  end
  if not redis.call('SET', KEYS[5], ARGV[2], 'NX', 'PX', ARGV[6]) then
    return {'exists'}
  end
  expires = tonumber(ARGV[2])
  local fields = {}
  for j = i, i + 2 * nmeta - 1 do
    fields[#fields + 1] = ARGV[j]
  end
  redis.call('HSET', KEYS[1], unpack(fields))
  i = i + 2 * nmeta
else
  local st = redis.call('HMGET', KEYS[1], 'status', 'expiresAt')
  if not st[1] then
    return {'notfound'}
  end
  expires = tonumber(st[2])
  if now >= expires then
    return {'expired'}
  end
  if st[1] ~= 'pending' then
    return {'started'}
  end
end

local total = tonumber(redis.call('HGET', KEYS[1], 'total') or '0')
local accepted = 0
local overflow = 0
-- Duplicates of proxies already in the check count as nothing; new proxies
-- beyond the cap count as skipped.
while i + 2 <= #ARGV do
  local itemID, mac, item = ARGV[i], ARGV[i + 1], ARGV[i + 2]
  i = i + 3
  if redis.call('SISMEMBER', KEYS[4], mac) == 0 then
    if total >= cap then
      overflow = overflow + 1
    else
      redis.call('SADD', KEYS[4], mac)
      redis.call('HSET', KEYS[2], itemID, item)
      redis.call('RPUSH', KEYS[3], itemID)
      total = total + 1
      accepted = accepted + 1
    end
  end
end

redis.call('HSET', KEYS[1], 'total', total)
redis.call('HINCRBY', KEYS[1], 'skipped', skipped + overflow)
redis.call('HINCRBY', KEYS[1], 'invalid', invalid)
for k = 1, 4 do
  redis.call('PEXPIREAT', KEYS[k], expires)
end
return {'ok', accepted, skipped + overflow}
