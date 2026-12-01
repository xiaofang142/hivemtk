-- wrk POST body 脚本（配合 wrk-bench.sh 使用）
wrk.method = "POST"
wrk.body = [[
{"action":"report","schema_version":"hivemtk.channel.v1","channel":"xiaohongshu","account_id":"bench","agent_id":1,"conversation_id":"c1","messages":[{"event_id":"e1","conversation_id":"c1","sender_id":"bench-user","sender_type":"customer","msg_type":"text","content":"hi","timestamp":1700000000000}]}
]]
wrk.headers["Content-Type"] = "application/json"
wrk.headers["Authorization"] = "Bearer test-token"
