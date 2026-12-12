// One verify run's throwaway PLC and PDS; verify:up (app/commands/verify_up.go) owns the ports, the data dir, the secrets and the process lifetime.
import fs from 'node:fs/promises'
import http from 'node:http'
import path from 'node:path'
import { TestNetworkNoAppView } from '@atproto/dev-env'

// The PDS and PLC call listen(port) with no host, which binds every interface; the run's account must stay unreachable from the network.
const listen = http.Server.prototype.listen
http.Server.prototype.listen = function (port, ...rest) {
  if (typeof port === 'number' && typeof rest[0] !== 'string') return listen.call(this, port, '127.0.0.1', ...rest)
  return listen.call(this, port, ...rest)
}

const dir = process.env.PDS_DATA_DIR
// Without an explicit data directory dev-env leaves two temp dirs behind per instance.
await fs.mkdir(`${dir}/blobs`, { recursive: true })
const net = await TestNetworkNoAppView.create({
  pds: {
    port: Number(process.env.PDS_PORT),
    dataDirectory: dir,
    blobstoreDiskLocation: `${dir}/blobs`,
    adminPassword: process.env.PDS_ADMIN_PASSWORD,
    jwtSecret: process.env.PDS_JWT_SECRET,
  },
  plc: { port: Number(process.env.PLC_PORT) },
})

// The PDS resolves every lexicon through PDS_LEXICON_AUTHORITY_DID and reads one hosted here from its own store, so consent expands the working tree's blue.morgen.access instead of the published one.
const lexicons = []
for (const file of await fs.readdir(process.env.PDS_LEXICONS, { recursive: true })) {
  if (file.endsWith('.json')) lexicons.push(JSON.parse(await fs.readFile(path.join(process.env.PDS_LEXICONS, file), 'utf8')))
}
const authority = net.pds.getAgent()
await authority.createAccount({ handle: 'lexicons.test', email: 'lexicons@example.com', password: process.env.PDS_ADMIN_PASSWORD })
for (const lexicon of lexicons) {
  await authority.com.atproto.repo.putRecord({
    repo: authority.assertDid,
    collection: 'com.atproto.lexicon.schema',
    rkey: lexicon.id,
    record: { $type: 'com.atproto.lexicon.schema', ...lexicon },
    validate: false,
  })
}
net.pds.ctx.cfg.lexicon.didAuthority = authority.assertDid

console.log(JSON.stringify({ pds: net.pds.url, plc: net.plc.url }))

const stop = async () => {
  await net.close()
  process.exit(0)
}
process.on('SIGTERM', stop)
process.on('SIGINT', stop)
