// Used only with the disposable guests and WireGuard clients in network.mjs.
// Measurements are aggregate counts or resource metrics. Never save API state.
import assert from 'node:assert/strict';
import {mkdirSync,writeFileSync,appendFileSync} from 'node:fs';
import {setTimeout as sleep} from 'node:timers/promises';

const teams=['blue','green'];
const resourceScript=`
  cd /sys/fs/cgroup
  awk '/^usage_usec /{print $2}' cpu.stat
  cat memory.current
  awk '/^oom_kill /{print $2}' memory.events
  df -k /var/tmp | awk 'END{print $3}'
  cat /proc/sys/net/netfilter/nf_conntrack_count
  cat /proc/sys/net/netfilter/nf_conntrack_max
`;
function resources(raw){
  const values=raw.split(/\s+/).map(Number);
  assert.equal(values.length,6);
  assert.ok(values.every(Number.isFinite));
  const [cpuUsec,memoryBytes,oomKills,tempKiB,tracked,trackLimit]=values;
  assert.equal(oomKills,0,'VM worker OOM kill');
  assert.ok(tracked<trackLimit,'connection tracking exhausted');
  return {cpuUsec,memoryBytes,oomKills,tempKiB,tracked,trackLimit};
}

// Both clients run concurrently. The target and expected ID come exclusively
// from the fixture. Use the Linux uptime clock to exclude Docker CLI latency.
const workload=`
  set -eu
  trap 'touch /tmp/failed' EXIT
  while test ! -e /tmp/stop; do
    read -r a unused </proc/uptime
    id=$(timeout 5 wget -qO- "$1/")
    test "$id" = "$2"
    read -r b unused </proc/uptime
    timeout 10 wget -qO /tmp/body "$1/sample"
    test "$(wc -c </tmp/body)" -eq 262144
    read -r c unused </proc/uptime
    awk -v a="$a" -v b="$b" -v c="$c" 'BEGIN{printf "%.0f %.0f\\n", (b-a)*1000, (c-b)*1000}' >>/tmp/times
    sleep 2
  done
  trap - EXIT
  touch /tmp/done
`;
function measurements(raw){
  const rows=raw.split('\n').map(s=>s.trim().split(/\s+/).map(Number));
  assert.ok(rows.every(row=>row.length===2 && row.every(n=>Number.isFinite(n) && n>=0)));
  const total=rows.reduce((sum,row)=>sum+row[1],0);
  const latency=rows.map(r=>r[0]).sort((a,b)=>a-b);
  return {requests:rows.length,p95Ms:latency[Math.ceil(rows.length*0.95)-1],
    transferKiBps:total?Math.round(256000*rows.length/total):null};
}

export async function observe({project,docker,compose,targets,ids,read,local,host,extended}){
  const seconds=extended?4*60*60:60;
  const file='dist/'+project+'.jsonl';
  mkdirSync('dist',{recursive:true});
  writeFileSync(file,JSON.stringify({seconds,started:new Date().toISOString(),mode:extended?'soak':'sample'})+'\n',{flag:'wx'});
  console.log('Recording '+seconds+' seconds of client traffic in '+file);
  const record=entry=>appendFileSync(file,JSON.stringify(entry)+'\n');
  const workers=Object.fromEntries(teams.map(t=>[t,compose('ps','-q',t+'-vm')]));
  for(const team of teams){
    assert.match(ids[team],/^[a-f0-9-]{36}$/);
    docker('exec','-d',project+'-'+team,'sh','-c',workload,
      'fixture','http://'+targets[team],ids[team]);
  }
  const start=performance.now();
  let last=start;
  const previous={blue:0,green:0};
  for(;;){
    await sleep(extended?45000:10000);
    const state=await host('state');
    assert.equal(state.Phase,'running');
    const sample={time:new Date().toISOString()};
    for(const [i,team] of teams.entries()){
      assert.equal(state.Teams.find(t=>t.ID===i+1).Score,i===0?10:0);
      const view=state.Networks.find(n=>n.Team===i+1);
      assert.ok(view.Online && view.Open);
      const metrics=measurements(local(team,'sh','-ec','test ! -e /tmp/failed; cat /tmp/times'));
      assert.ok(metrics.requests>previous[team],team+' workload stalled');
      previous[team]=metrics.requests;
      const vm=resources(docker('exec',workers[team],'sh','-ec',resourceScript));
      assert.equal(read(team,targets[teams[1-i]]),'blocked');
      sample[team]={...metrics,...vm,drops:view.Drops};
    }
    const health=compose('ps','--format','{{.Health}}').split(/\s+/);
    assert.equal(health.length,10);
    assert.ok(health.every(value=>value==='healthy'),'service health changed');
    const now=performance.now();
    assert.ok(now-last<120000,'monitoring gap over two minutes');
    last=now;
    sample.elapsedSeconds=Math.floor((now-start)/1000);
    record(sample);
    if(sample.elapsedSeconds>=seconds) break;
  }
  for(const team of teams) local(team,'touch','/tmp/stop');
  for(const team of teams) local(team,'sh','-ec',
    'for i in $(seq 1 20); do test ! -e /tmp/failed; if test -e /tmp/done; then exit 0; fi; sleep 1; done; exit 1');
  record({completed:true,seconds});
  console.log(extended?'Four-hour measurement complete.':'Short measurement complete. Four-hour validation remains pending.');
}
