# Native Avi session bridge

Call `avi.Avi.newClient()` / `AviNewClient()` once per session. Run `client.execute(json)` off main, serially. `client.close()` permanently cancels; create a fresh client to reconnect. Never log requests/responses. All replies are JSON objects, failures have `error` (safe string). Missing fields in successful replies are unchanged. Poll every second while connected (no overlapping calls). Do not reset local composer edits on tick. Never automatically resubmit a mutation.

Commands:
- `{op:"pair",qr:string}` with raw QR JSON string (show origin before confirming) → `{origin:string,token:string,expiresAt:number}`. Persist securely then connect. Manual connection accepts HTTPS origin + API key instead.
- `{op:"connect",origin:string,token:string}` → `catalog`, `groups`, `methods` (global string array).
- `{op:"server"}` only if methods contains `server:info` → `{server:{activeProfileId:string,profiles:[{id,name,color:string|null,running:bool}],mcpServers:[{name,status,enabled:bool,toolCount:int}],skills:[{name,scope,userInvocable:bool}]}}`.
- `{op:"open",id:string}` or `{op:"create",path:string}` (global `conversations:create`, path from group, empty = home) → `chat`. `{op:"refresh"}` → updated groups and catalog. `{op:"tick"}` → optional `chat`, `groups`, `notifications:[{id,title,kind}]` (kind = completed/approval/input). Local notifications only with user opt-in.
- `{op:"send",id,text,model,effort,permission,mode,audio}` → `{}`. `audio` optional standard base64 WAV PCM16 mono 16k max 5 MiB, only if selected model.audio. mode = chat/plan/ultra/goal/pursuit. effort empty = default. `permission` = read_only/ask_for_approval/approve_for_me/full_access. Permission chosen with + is sent with next message. Enable send only if chat.methods contains `chat:send`, goal/pursuit also require `goals:start`. Disable audio for starting a Goal without text.
- `{op:"side",id}` (`side-chats:create` and parent empty) → `chat` newly selected. `open` switches to side or parent. Do not call `side-chats:close` for navigation: it permanently deletes the thread. `{op:"stop",id}` (`chat:stop`) → `{}`. All mutations require current chat id except create.

Response fields (strings unless annotated; arrays never null):
- `catalog:{models:[{id,label,efforts:[string],audio:bool}],levels:[{id,model,effort}],model}`. label is provider/model; configured slider preserves order. Use Advanced even without levels.
- `groups:[{title,path,bots:bool,items:[{id,title}]}]` with Bots first when supported. No create under bots.
- `chat:{id,title,parent,sides:[{id,title}],methods:[string],messages:[{id,role,text}],running:bool,model,effort,mode,permission}`. parent empty except side chats. Allow switching to parent without closing the side. On open hydrate composer from chat.
