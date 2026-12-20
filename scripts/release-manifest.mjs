// Run in a directory containing a verified release, before publication.
// Only public data goes here. The release signer stays outside CI.
import {createHash,verify,createPublicKey,createPrivateKey,sign} from 'node:crypto'
import {homedir} from 'node:os'
import {readFileSync,writeFileSync,openSync,fstatSync,constants,closeSync} from 'node:fs'

const version=process.argv[2]
if (!/^\d+\.\d+\.\d+$/.test(version)) throw Error('expected version x.y.z')
const files={}
const hash=name=>createHash('sha256').update(readFileSync(name)).digest('hex')
for(const line of readFileSync('SHA256SUMS.txt','utf8').trim().split('\n')){
 const match=/^([0-9a-f]{64})  (vpnlock-[a-z0-9.-]+)$/.exec(line)
 if(!match || files[match[2]] || hash(match[2])!==match[1]) throw Error('invalid checksum list')
 files[match[2]]=match[1]
}
for(const suffix of ['macos.dmg','macos.zip','windows-arm64.zip','windows-amd64.zip','linux-amd64.tar.gz',
 'linux-amd64','linux-arm64','darwin-amd64','darwin-arm64','windows-arm64.exe','windows-amd64.exe']){
 if(!files['vpnlock-'+suffix]) throw Error('missing '+suffix)
}
const raw=Buffer.from(JSON.stringify({version,files},null,2)+'\n')
if(process.argv[3]==='prepare'){
 writeFileSync('manifest.json',raw)
}else{
 const source=readFileSync(new URL('../geoip/release.go',import.meta.url),'utf8')
 const x=source.match(/releasePublicKey\s*=\s*"([^"]+)"/)[1]
 const publicKey=createPublicKey({format:'jwk',key:{kty:'OKP',crv:'Ed25519',x}})
 const message=Buffer.concat([Buffer.from('vpnlock/update/v1:'),raw])
 if(process.argv[3]==='sign'){
   if(process.env.CI) throw Error('local signing only')
   const fd=openSync(homedir()+'/nvpn-backups/2026-12-20-vpnlock-release/manifest.pem',constants.O_RDONLY|constants.O_NOFOLLOW)
   try {
     const st=fstatSync(fd)
     if(!st.isFile() || st.uid!==process.getuid() || (st.mode&0o777)!==0o600) throw Error('expected owner-only key file')
     const pem=readFileSync(fd)
     try {
       const key=createPrivateKey(pem)
       if(!createPublicKey(key).equals(publicKey)) throw Error('unexpected release key')
       const sig=sign(null,message,key)
       if(!verify(null,message,publicKey,sig)) throw Error('signature check failed')
       writeFileSync('manifest.json',raw,{flag:'wx'})
       writeFileSync('manifest.json.sig',sig,{flag:'wx'})
     } finally {pem.fill(0)}
   } finally {closeSync(fd)}
 }
 if(!readFileSync('manifest.json').equals(raw) ||
   !verify(null,message,publicKey,readFileSync('manifest.json.sig'))){
   throw Error('invalid signature')
 }
 console.log('### VirusTotal\n\nСсылки по SHA-256. Наличие отчёта зависит от базы VirusTotal.\n')
 for(const name of [...Object.keys(files),'SHA256SUMS.txt','manifest.json','manifest.json.sig']){
  console.log('- ['+name+'](https://www.virustotal.com/gui/file/'+hash(name)+')')
 }
}
