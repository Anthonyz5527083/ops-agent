'use strict';
const $ = id => document.getElementById(id);
const ids = ['mount','oom','image','exit137'];
const key = 'ops-agent.practice.v1';
const requested = new URLSearchParams(location.search).get('lang');
let zh = requested ? requested === 'zh' : navigator.language.startsWith('zh');
let selected = 'mount', step = 0, warning = false, heat = false;
let done = new Set();
try {
  const saved = JSON.parse(localStorage.getItem(key));
  if (Array.isArray(saved)) done = new Set(ids.filter(id => saved.includes(id)));
} catch { /* Storage may be disabled. The lab still works in memory. */ }
const t = (cn, en) => zh ? cn : en;
function scenario(id) {
  switch (id) {
    case 'mount': return [
      t('配置键缺失','Missing config key'),
      t('发布清单要求 mode=safe。只给 checkout-settings 新增缺失键，不覆盖已有值。','The release requires mode=safe. Add only the missing key in checkout-settings.'),
      t('模拟批准补键','Simulate approval'),
      t('同一 Pod 已 Ready，应用读到 mode=safe。','The same Pod is Ready and reads mode=safe.'),
      t('重启不会生成缺失的配置键。请对照发布清单。','Restarting cannot supply a missing key. Check the release manifest.')
    ];
    case 'oom': return [
      t('内存耗尽','Memory exhaustion'),
      t('演练补充证据：新版本内存持续增长，节点无压力。由值班员回滚版本。','In this exercise, memory grew after a release. The node has headroom. An operator rolls back.'),
      t('模拟人工回滚','Simulate rollback'),
      t('替代实例 Ready，内存曲线稳定，重启数未增长。','The replacement is Ready, memory is stable and restarts are flat.'),
      t('单纯重启只能暂时缓解，先核对发布与内存曲线。','A restart alone may give temporary relief. Check the rollout and the memory trend.')
    ];
    case 'image': return [
      t('镜像拉取失败','Image pull failure'),
      t('演练补充证据：镜像仓库没有新标签。由值班员恢复上一版可用的镜像摘要。','In this exercise the registry lacks the new tag. An operator restores the last working image digest.'),
      t('模拟恢复镜像','Simulate image rollback'),
      t('新实例拉取到预期镜像并已 Ready。','The replacement pulled the expected image and is Ready.'),
      t('原标签仍然不存在。重启会再次触发退避。','The tag is still absent. Another restart will hit the same backoff.')
    ];
    default: return [
      t('退出码 137','Exit code 137'),
      t('只有退出码，缺少 OOMKilled 记录。保留待查状态，交给值班员补查终止时间线。','There is no OOMKilled reason. Keep the issue open and ask an operator to check the termination timeline.'),
      t('转人工核查','Escalate for evidence'),
      t('证据不足，未执行修复，不写入已恢复案例。','Insufficient evidence. No remediation or recovery record.'),
      t('SIGKILL 还有其他可能原因，例如超时强制终止。不能直接认定 OOM。','SIGKILL can also follow a termination timeout. It does not establish an OOM.')
    ];
  }
}
function node(parent, tag, text, className) {
  const el = document.createElement(tag);
  if (text) el.textContent = text;
  if (className) el.className = className;
  parent.append(el);
  return el;
}
function button(parent, id, label, action, primary = false) {
  const el = node(parent,'button',label,primary ? 'action' : '');
  el.id = id;
  el.onclick = action;
  return el;
}
function openScene(id) {
  selected = id;
  step = 0;
  warning = false;
  draw(true);
}
function finish() {
  step = 3;
  done.add(selected);
  try { localStorage.setItem(key, JSON.stringify([...done])); } catch {}
  draw(true);
}
function draw(focus = false) {
  const previous = document.activeElement?.id;
  const lang = zh ? 'zh' : 'en';
  document.documentElement.lang = zh ? 'zh-CN' : 'en';
  $('lang').textContent = t('English','中文');
  $('title').textContent = t('Kubernetes 值班演练','Kubernetes on-call lab');
  $('intro').textContent = t('选一个故障，核对证据，再决定怎样处理。','Choose an incident, check the evidence and decide what to do.');
  $('safe').textContent = t('模拟数据 · 不连接集群','Simulated · No cluster access');
  $('foot').textContent = t('只在此浏览器记录进度。操作与复验均为模拟。','Progress stays in this browser. All actions and checks are simulated.');
  $('choose').textContent = t('故障场景','INCIDENTS');
  $('reset').textContent = t('清空演练进度','Reset progress');
  const memory = ids.filter(id => done.has(id) && id !== 'exit137');
  $('memory').textContent = t('演练知识库','Practice library') + ' · ' + memory.length;
  $('memory').setAttribute('aria-pressed', String(selected === 'memory'));
  $('score').textContent = t('已完成 ','Completed ') + done.size + ' / ' + ids.length;
  const nav = $('scenarios'), panel = $('panel');
  nav.replaceChildren();
  panel.replaceChildren();
  ids.forEach((id,i) => {
    const el = button(nav,'scene-'+id,(done.has(id) ? '✓' : '0'+(i+1)) + '  ' + scenario(id)[0],()=>openScene(id));
    node(el,'small',reports[id][lang].Kind);
    el.setAttribute('aria-pressed', String(id === selected));
  });
  if (selected === 'memory') {
    node(panel,'h2',t('已复验的演练案例','Verified practice cases'));
    node(panel,'p',t('复演可查看上次处理记录。证据不足的场景不会入库。','Replay a scenario to recall its resolution. Inconclusive cases stay out.'));
    if (!memory.length) node(panel,'div',t('完成一次模拟修复和两轮检查后，案例会出现在这里。','Complete a simulated fix and two checks to add your first case.'),'message');
    for (const id of memory) {
      const article = node(panel,'article'), scene = scenario(id);
      const row = node(article,'div','','row');
      node(row,'h3',reports[id][lang].Kind);
      button(row,'repeat-'+id,t('复演','Replay'),()=>openScene(id));
      node(article,'p',scene[1]);
      node(article,'span','2 / 2 · '+scene[3],'tag');
    }
  } else {
    const id = selected, report = reports[id][lang], scene = scenario(id);
    const uncertain = id === 'exit137';
    const steps = node(panel,'div','','steps');
    const labels = [t('核对证据','Diagnose'),t('选择操作','Respond'),uncertain ? t('交接','Handoff') : t('复验归档','Verify')];
    labels.forEach((label,i)=>node(steps,'span','0'+(i+1)+'  '+label,i <= (step === 0 ? 0 : step === 1 ? 1 : 2) ? 'on' : ''));
    const row = node(panel,'div','','row');
    node(row,'h2',report.Namespace+' / '+report.Pod);
    const result = id==='mount' ? t('原实例模拟恢复','Same Pod recovered') : t('原实例已替换 · 工作负载模拟恢复','Pod replaced · Workload recovered');
    node(row,'span',step===3 && !uncertain ? result : report.Kind,'tag'+(step===3 && !uncertain ? '' : ' warn'));
    if (step === 0) {
      const terminal = node(panel,'div','','terminal'), prompt = node(terminal,'div','','prompt');
      const command = 'kubectl why --demo '+id+' --lang '+lang;
      const code = node(prompt,'span',command);
      button(prompt,'copy',t('复制','Copy'),async e=>{
        const b = e.currentTarget;
        try { await navigator.clipboard.writeText(command); b.textContent = t('已复制','Copied'); }
        catch { window.getSelection()?.selectAllChildren(code); b.textContent = t('请手动复制','Copy manually'); }
      });
      const pre = node(terminal,'pre',report.Evidence.join('\n')+'\n');
      node(pre,'strong',report.Summary);
      const install=node(panel,'a',t('安装 kubectl why ↗','Install kubectl why ↗'));
      install.href='https://github.com/Anthonyz5527083/ops-agent/blob/main/README'+t('','.en')+'.md#kubectl-why';
      install.target='_blank';install.rel='noreferrer';
      node(panel,'p',report.Next);
      if (memory.includes(id)) node(panel,'div',t('上次复验通过 · ','Previously verified · ')+scene[3],'history');
      node(panel,'div',scene[1],'message');
      if (!uncertain && (id === 'mount' || heat)) {
        button(panel,'heat',heat ? t('模拟温度复验正常','Simulate normal rechecks') : t('+ 模拟同节点高温','+ Simulate high inlet temperature'),()=>{heat=!heat;warning=false;draw(true);});
        if (heat) node(panel,'div',t('worker-02 · 39.5 °C，暂停变更。先核查机房环境。','worker-02 · 39.5 °C. Pause changes and inspect the rack first.'),'message caution');
      }
      if (warning) node(panel,'div',scene[4],'message caution');
      const actions = node(panel,'div','','buttons');
      button(actions,'respond',scene[2],()=>{warning=false;if (uncertain) finish(); else {step=1;draw(true);}},true).disabled = heat && !uncertain;
      button(actions,'wrong',uncertain ? t('判定为 OOM','Assume OOM') : t('只重启 Pod','Just restart'),()=>{warning=true;draw(true);}).disabled=heat && !uncertain;
    } else if (step < 3) {
      node(panel,'div',scene[1],'message');
      node(panel,'h3',t('模拟复验','Simulated checks')+' · '+(step-1)+' / 2');
      if (step === 2) node(panel,'div','✓ '+scene[3],'proof');
      node(panel,'p',t('需要连续两次正常。实际值班还需确认请求成功率与延迟。','Require two healthy samples. In real incidents also verify success rate and latency.'));
      button(node(panel,'div','','buttons'),'check',step===1 ? t('执行第一次检查','Run first check') : t('再次检查并归档','Recheck and archive'),()=>{if (step===2) finish(); else {step=2;draw(true);}},true);
    } else {
      node(panel,'div',uncertain ? scene[3] : '✓ 2 / 2 · '+scene[3],uncertain?'message caution':'proof');
      node(panel,'p',uncertain ? report.Next : t('演练记录已归档。再次打开同一场景可查看上次的处理方式。','Practice case archived. Replay this incident to recall what worked.'));
      const actions = node(panel,'div','','buttons');
      button(actions,'next',t('下一场景','Next incident'),()=>openScene(ids[(ids.indexOf(id)+1)%ids.length]),true);
      button(actions,'review',t('查看知识库','View library'),()=>openScene('memory'));
    }
  }
  if (focus) {
    const target = ['wrong','heat','check'].includes(previous) && $(previous) || panel.querySelector('h2');
    if (target.tagName==='H2') target.tabIndex=-1;
    target.focus({preventScroll:true});
    target.scrollIntoView({block:'nearest'});
  }
}
$('memory').onclick = ()=>openScene('memory');
$('reset').onclick = ()=>{ heat=false;done.clear(); try {localStorage.removeItem(key);} catch {} openScene('mount'); };
$('lang').onclick = ()=>{
  zh = !zh;
  try { history.replaceState(null,'','?lang='+(zh?'zh':'en')); } catch {}
  draw();
};
draw();
