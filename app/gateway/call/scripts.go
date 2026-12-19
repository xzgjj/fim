package call

import "github.com/redis/go-redis/v9"

// createScript atomically checks callId/busy keys, creates the ringing call
// hash, sets both busy markers and registers the ring deadline.
// KEYS: callKey, busyCaller, busyCallee, deadlineZSet.
// ARGV: callId, callerId, calleeId, callerDeviceId, media, owner, now, ttlMs, deadline.
var createScript = redis.NewScript(`
local callKey = KEYS[1]
local busyCaller = KEYS[2]
local busyCallee = KEYS[3]
local zset = KEYS[4]
local callId = ARGV[1]
local callerId = ARGV[2]
local calleeId = ARGV[3]
local callerDevice = ARGV[4]
local media = ARGV[5]
local owner = ARGV[6]
local now = ARGV[7]
local ttl = ARGV[8]
local deadline = ARGV[9]
local existing = redis.call('HMGET', callKey, 'callerId', 'calleeId', 'state')
if existing[1] then
  if existing[1] == callerId and existing[2] == calleeId and existing[3] == 'ringing' then
    return 'exists'
  end
  return 'conflict'
end
if redis.call('EXISTS', busyCaller) == 1 or redis.call('EXISTS', busyCallee) == 1 then
  return 'busy'
end
redis.call('HSET', callKey,
  'callId', callId, 'callerId', callerId, 'calleeId', calleeId,
  'callerDeviceId', callerDevice, 'calleeDeviceId', '', 'media', media,
  'state', 'ringing', 'ownerGateway', owner, 'createdAt', now, 'acceptedAt', '')
redis.call('PEXPIRE', callKey, ttl)
redis.call('SET', busyCaller, callId, 'PX', ttl)
redis.call('SET', busyCallee, callId, 'PX', ttl)
redis.call('ZADD', zset, deadline, callId)
return 'ok'
`)

// acceptScript atomically moves ringing -> connected; only the first callee
// device wins, later accepts observe state=connected and the stored device.
// KEYS: callKey, deadlineZSet.
// ARGV: callId, calleeId, deviceId, now, ttlMs, deadline, busyKeyPrefix.
var acceptScript = redis.NewScript(`
local callKey = KEYS[1]
local zset = KEYS[2]
local callId = ARGV[1]
local calleeId = ARGV[2]
local deviceId = ARGV[3]
local now = ARGV[4]
local ttl = ARGV[5]
local deadline = ARGV[6]
local busyPrefix = ARGV[7]
local v = redis.call('HMGET', callKey, 'state', 'calleeId', 'callerId', 'callerDeviceId', 'calleeDeviceId', 'media')
if not v[1] then
  return {'missing'}
end
local state = v[1]
if state ~= 'ringing' then
  return {'state', state, v[2] or '', v[5] or ''}
end
if v[2] ~= calleeId then
  return {'forbidden'}
end
redis.call('HSET', callKey, 'state', 'connected', 'acceptedAt', now, 'calleeDeviceId', deviceId)
redis.call('PEXPIRE', callKey, ttl)
redis.call('SET', busyPrefix .. v[3], callId, 'PX', ttl)
redis.call('SET', busyPrefix .. v[2], callId, 'PX', ttl)
redis.call('ZADD', zset, deadline, callId)
return {'ok', v[3], v[4] or '', v[6] or ''}
`)

// transitionScript atomically applies reject/cancel/hangup/timeout/max_duration.
// KEYS: callKey, deadlineZSet.
// ARGV: callId, actorId, mode, now, tombstoneTtlMs, busyKeyPrefix.
// Modes: reject (ringing, actor=callee), cancel (ringing, actor=caller),
// hangup (participant; ringing->cancelled/rejected, connected->ended),
// timeout (ringing->timeout), max_duration (connected->ended).
var transitionScript = redis.NewScript(`
local callKey = KEYS[1]
local zset = KEYS[2]
local callId = ARGV[1]
local actor = ARGV[2]
local mode = ARGV[3]
local now = ARGV[4]
local ttl = ARGV[5]
local busyPrefix = ARGV[6]
local v = redis.call('HMGET', callKey, 'state', 'callerId', 'calleeId', 'callerDeviceId', 'calleeDeviceId', 'acceptedAt', 'media')
if not v[1] then
  return {'missing'}
end
local state = v[1]
local callerId = v[2]
local calleeId = v[3]
local newState = nil
if mode == 'reject' then
  if state ~= 'ringing' then return {'state', state} end
  if actor ~= calleeId then return {'forbidden'} end
  newState = 'rejected'
elseif mode == 'cancel' then
  if state ~= 'ringing' then return {'state', state} end
  if actor ~= callerId then return {'forbidden'} end
  newState = 'cancelled'
elseif mode == 'hangup' then
  if actor ~= callerId and actor ~= calleeId then return {'forbidden'} end
  if state == 'ringing' then
    if actor == callerId then newState = 'cancelled' else newState = 'rejected' end
  elseif state == 'connected' then
    newState = 'ended'
  else
    return {'state', state}
  end
elseif mode == 'timeout' then
  if state ~= 'ringing' then return {'state', state} end
  newState = 'timeout'
elseif mode == 'max_duration' then
  if state ~= 'connected' then return {'state', state} end
  newState = 'ended'
else
  return {'badmode'}
end
redis.call('HSET', callKey, 'state', newState, 'endedAt', now)
redis.call('PEXPIRE', callKey, ttl)
if redis.call('GET', busyPrefix .. callerId) == callId then
  redis.call('DEL', busyPrefix .. callerId)
end
if redis.call('GET', busyPrefix .. calleeId) == callId then
  redis.call('DEL', busyPrefix .. calleeId)
end
redis.call('ZREM', zset, callId)
return {'ok', state, newState, callerId, calleeId, v[4] or '', v[5] or '', v[6] or '', v[7] or ''}
`)
