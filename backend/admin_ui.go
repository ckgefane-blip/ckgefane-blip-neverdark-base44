package main

import (
	"net/http"
)

func (s *Server) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(adminDashboardHTML))
}

const adminDashboardHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>NEVERDARK · Owner Console</title>
<style>
  :root{
    color-scheme:dark;
    --bg:#090806; --side:#0e0c09; --card:#14120e; --card2:#191611;
    --border:#2a2318; --gold:#d4a84f; --gold2:#f1d38a; --goldDim:rgba(212,168,79,.16);
    --text:#f4efe6; --muted:#978e7f; --ok:#4ade80; --warn:#fbbf24; --bad:#f87171;
  }
  *{box-sizing:border-box}
  body{margin:0;background:radial-gradient(1200px 600px at 75% -10%,rgba(212,168,79,.08),transparent 60%),var(--bg);color:var(--text);font-family:Inter,system-ui,-apple-system,sans-serif;min-height:100vh;display:flex}
  .sidebar{width:236px;background:linear-gradient(180deg,#100e0b 0%,#0b0907 100%);border-right:1px solid var(--border);display:flex;flex-direction:column;padding:20px 14px;position:fixed;top:0;bottom:0;left:0;z-index:30;transition:transform .2s}
  .brand{display:flex;flex-direction:column;align-items:center;gap:8px;padding:6px 0 18px;border-bottom:1px solid rgba(212,168,79,.12);margin-bottom:14px}
  .logo{width:46px;height:46px;border-radius:50%;border:1.5px solid var(--gold);display:grid;place-items:center;font-weight:800;font-size:20px;color:var(--gold2);background:radial-gradient(circle,rgba(212,168,79,.22),rgba(212,168,79,.03));box-shadow:0 0 18px rgba(212,168,79,.22)}
  .brand-name{letter-spacing:.2em;font-size:12px;font-weight:700;color:var(--gold2)}
  .nav{display:flex;flex-direction:column;gap:4px;overflow-y:auto;flex:1}
  .nav button{background:none;border:1px solid transparent;color:var(--muted);padding:10px 12px;border-radius:10px;display:flex;align-items:center;justify-content:space-between;font-size:13px;font-weight:600;cursor:pointer;text-align:left;transition:.15s}
  .nav button:hover{color:var(--text);background:rgba(255,255,255,.03)}
  .nav button.active{color:var(--gold2);background:linear-gradient(90deg,rgba(212,168,79,.2),rgba(212,168,79,.04));border-color:rgba(212,168,79,.32)}
  .side-foot{margin-top:12px;padding:12px;border-radius:12px;background:var(--card);border:1px solid var(--border);font-size:11.5px}
  .dot{display:inline-block;width:8px;height:8px;border-radius:50%;background:var(--ok);margin-right:6px;box-shadow:0 0 8px var(--ok)}
  .main{flex:1;margin-left:236px;padding:20px 26px 40px;max-width:1380px}
  .topbar{display:flex;justify-content:space-between;align-items:center;gap:14px;flex-wrap:wrap;padding-bottom:16px;border-bottom:1px solid rgba(212,168,79,.16);margin-bottom:18px}
  .title{font-size:21px;font-weight:700;color:var(--gold2);letter-spacing:.02em}
  .subtitle{font-size:12.5px;color:var(--muted);margin-top:2px}
  .top-actions{display:flex;align-items:center;gap:10px;flex-wrap:wrap}
  .pill{display:inline-flex;align-items:center;gap:6px;padding:6px 12px;border-radius:999px;background:var(--card);border:1px solid var(--border);font-size:12px;color:var(--text)}
  .auth-box{display:flex;gap:6px;align-items:center;flex-wrap:wrap}
  input,select,textarea{background:var(--card);border:1px solid var(--border);color:var(--text);padding:8px 10px;border-radius:8px;font-size:12.5px;outline:none}
  input:focus,textarea:focus{border-color:var(--gold)}
  .btn{background:linear-gradient(180deg,#e4be6d,#c4943a);color:#141008;border:0;border-radius:9px;padding:8px 13px;font-weight:700;font-size:12.5px;cursor:pointer}
  .btn.sec{background:var(--card2);color:var(--text);border:1px solid var(--border)}
  .btn.bad{background:rgba(248,113,113,.15);color:var(--bad);border:1px solid rgba(248,113,113,.38)}
  .kpis{display:grid;grid-template-columns:repeat(auto-fit,minmax(210px,1fr));gap:14px;margin-bottom:16px}
  .kpi{background:linear-gradient(180deg,#16130f,#110f0c);border:1px solid var(--border);border-radius:14px;padding:15px 16px;position:relative;overflow:hidden}
  .kpi-val{font-size:26px;font-weight:800;color:var(--text);letter-spacing:-.02em}
  .kpi-lbl{font-size:12px;color:var(--muted);margin-top:3px;display:flex;justify-content:space-between}
  .kpi-up{color:var(--ok);font-weight:600}
  .mid-grid{display:grid;grid-template-columns:1.35fr 1fr;gap:14px;margin-bottom:16px}
  .bot-grid{display:grid;grid-template-columns:1.35fr 1fr;gap:14px}
  .card{background:linear-gradient(180deg,#15120e,#100e0b);border:1px solid var(--border);border-radius:14px;padding:16px}
  .card-h{display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;font-size:14.5px;font-weight:700;color:var(--text)}
  .chips{display:flex;gap:4px}
  .chip{background:var(--card2);border:1px solid var(--border);color:var(--muted);padding:4px 9px;border-radius:7px;font-size:11px;cursor:pointer}
  .chip.on{background:var(--gold);color:#141008;border-color:var(--gold);font-weight:700}
  table{width:100%;border-collapse:collapse;font-size:12.5px}
  th{text-align:left;color:var(--muted);font-weight:600;padding:8px 6px;border-bottom:1px solid var(--border)}
  td{padding:10px 6px;border-bottom:1px solid rgba(42,35,24,.45)}
  .avatar{width:28px;height:28px;border-radius:50%;display:inline-grid;place-items:center;background:var(--goldDim);border:1px solid rgba(212,168,79,.35);color:var(--gold2);font-size:11px;font-weight:700;margin-right:8px}
  .badge{display:inline-block;padding:2px 8px;border-radius:999px;font-size:11px;font-weight:700}
  .b-ok{background:rgba(74,222,128,.14);color:var(--ok)}
  .b-warn{background:rgba(251,191,36,.16);color:var(--warn)}
  .b-bad{background:rgba(248,113,113,.16);color:var(--bad)}
  .b-mut{background:rgba(255,255,255,.07);color:var(--muted)}
  .qa{display:grid;grid-template-columns:1fr 1fr;gap:10px}
  .qa button{background:linear-gradient(180deg,#1a1610,#13100c);border:1px solid rgba(212,168,79,.3);border-radius:12px;padding:18px 12px;color:var(--text);font-weight:600;font-size:12.5px;cursor:pointer;display:flex;flex-direction:column;align-items:center;gap:8px;transition:.15s}
  .qa button:hover{border-color:var(--gold);background:rgba(212,168,79,.1)}
  .hide{display:none!important}
  .mob-menu{display:none;background:var(--card);border:1px solid var(--border);color:var(--gold2);padding:7px 11px;border-radius:8px;cursor:pointer}
  .claim-card{background:var(--card2);border:1px solid var(--border);border-radius:12px;padding:14px;margin-bottom:10px}
  .look{background:#0d0c09;border:1px solid var(--border);padding:8px 10px;border-radius:8px;font-size:12px;margin:8px 0}
  @media(max-width:960px){
    .sidebar{transform:translateX(-100%)}
    .sidebar.open{transform:translateX(0)}
    .main{margin-left:0;padding:14px}
    .mid-grid,.bot-grid{grid-template-columns:1fr}
    .mob-menu{display:inline-flex}
  }
</style>
</head>
<body>
  <aside class="sidebar" id="sidebar">
    <div class="brand">
      <div class="logo">N</div>
      <div class="brand-name">NEVERDARK</div>
    </div>
    <nav class="nav" id="nav">
      <button class="active" data-t="dashboard" onclick="go('dashboard')"><span>Dashboard</span></button>
      <button data-t="payments" onclick="go('payments')"><span>Payments</span><span id="navBadge"></span></button>
      <button data-t="orders" onclick="go('orders')"><span>Subscriptions</span></button>
      <button data-t="customers" onclick="go('customers')"><span>Users</span></button>
      <button data-t="nodes" onclick="go('nodes')"><span>Servers &amp; Nodes</span></button>
      <button data-t="codes" onclick="go('codes')"><span>Codes &amp; Vouchers</span></button>
      <button data-t="settings" onclick="go('settings')"><span>Settings</span></button>
      <button data-t="audit" onclick="go('audit')"><span>Audit Logs</span></button>
    </nav>
    <div class="side-foot">
      <div><span class="dot"></span><b id="sysState">All Systems Online</b></div>
      <div class="subtitle" id="lastSync" style="margin-top:4px">Waiting for unlock</div>
    </div>
  </aside>

  <main class="main">
    <header class="topbar">
      <div style="display:flex;align-items:center;gap:10px">
        <button class="mob-menu" onclick="document.getElementById('sidebar').classList.toggle('open')">☰</button>
        <div>
          <div class="title">NEVERDARK · Owner Console</div>
          <div class="subtitle">Secure. Private. Unrestricted.</div>
        </div>
      </div>
      <div class="top-actions">
        <span class="pill"><span class="dot"></span>System Healthy</span>
        <button class="pill" onclick="go('payments')" style="cursor:pointer">🔔 <span id="bellCount">0</span></button>
        <div class="auth-box">
          <input id="sec" type="password" autocomplete="new-password" placeholder="Admin Secret" style="width:165px" />
          <input id="totp" type="text" autocomplete="one-time-code" inputmode="numeric" maxlength="6" placeholder="TOTP" style="width:72px" />
          <button class="btn" onclick="unlock()">Unlock</button>
        </div>
      </div>
    </header>

    <section id="view-dashboard" class="pane">
      <div class="kpis">
        <div class="kpi"><div class="kpi-val" id="kUsers">—</div><div class="kpi-lbl"><span>Total Users</span><span class="kpi-up" id="kActive">0 active</span></div><svg viewBox="0 0 200 32" width="100%" height="28"><path d="M0,28 Q35,20 70,22 T140,12 T200,4" fill="none" stroke="#d4a84f" stroke-width="2"/></svg></div>
        <div class="kpi"><div class="kpi-val" id="kClaims">—</div><div class="kpi-lbl"><span>Pending Claims</span><span class="kpi-up">10s auto-poll</span></div><svg viewBox="0 0 200 32" width="100%" height="28"><path d="M0,26 Q40,12 90,18 T150,8 T200,10" fill="none" stroke="#d4a84f" stroke-width="2"/></svg></div>
        <div class="kpi"><div class="kpi-val" id="kNodes">—</div><div class="kpi-lbl"><span>Exit Nodes</span><span class="kpi-up">VLESS / Reality</span></div><svg viewBox="0 0 200 32" width="100%" height="28"><path d="M0,18 Q50,16 100,14 T200,10" fill="none" stroke="#d4a84f" stroke-width="2"/></svg></div>
        <div class="kpi"><div class="kpi-val" id="kRev">—</div><div class="kpi-lbl"><span>Confirmed Revenue</span><span class="kpi-up" id="kRevSub">Manual Ledger</span></div><svg viewBox="0 0 200 32" width="100%" height="28"><path d="M0,28 Q45,25 95,18 T160,11 T200,3" fill="none" stroke="#d4a84f" stroke-width="2"/></svg></div>
      </div>

      <div class="mid-grid">
        <div class="card">
          <div class="card-h">
            <span>Orders &amp; Revenue Overview</span>
            <div class="chips"><button class="chip on" onclick="setRange(7,this)">7d</button><button class="chip" onclick="setRange(14,this)">14d</button><button class="chip" onclick="setRange(30,this)">30d</button></div>
          </div>
          <svg id="revChart" viewBox="0 0 600 190" width="100%" height="185">
            <text x="300" y="95" text-anchor="middle" fill="#978e7f" font-size="13">Unlock to load live order history</text>
          </svg>
        </div>

        <div class="card">
          <div class="card-h"><span>Global Connection Map</span><span class="badge b-mut" id="mapBadge">0 Nodes</span></div>
          <svg viewBox="0 0 500 220" width="100%" height="185" style="background:radial-gradient(circle at 55% 45%,rgba(212,168,79,.09),transparent 70%);border-radius:10px">
            <g fill="#231e17" stroke="#342b1e" stroke-width="1">
              <path d="M60,55 L135,45 L155,85 L120,115 L75,105 Z"/>
              <path d="M125,125 L165,135 L155,195 L125,190 Z"/>
              <path d="M225,50 L295,45 L305,85 L235,90 Z"/>
              <path d="M235,100 L295,100 L305,165 L250,175 L230,135 Z"/>
              <path d="M305,55 L425,50 L440,120 L345,130 L310,95 Z"/>
              <path d="M385,155 L440,155 L445,190 L390,190 Z"/>
            </g>
            <g id="mapArcs" fill="none" stroke="#d4a84f" stroke-opacity=".5" stroke-width="1.3"></g>
            <g id="mapNodes" fill="#f5d98e"></g>
          </svg>
        </div>
      </div>

      <div class="bot-grid">
        <div class="card">
          <div class="card-h"><span>Recent Users</span><button class="btn sec" onclick="go('customers')">View All →</button></div>
          <table><thead><tr><th>User Key</th><th>Plan</th><th>Status</th><th>Days Left</th></tr></thead><tbody id="recentUsersBody"><tr><td colspan="4" class="subtitle">Unlock to load live accounts</td></tr></tbody></table>
        </div>
        <div class="card">
          <div class="card-h"><span>Quick Actions</span></div>
          <div class="qa">
            <button onclick="go('payments')"><span>💳</span>Review Claims</button>
            <button onclick="go('customers')"><span>👥</span>Manage Users</button>
            <button onclick="go('nodes')"><span>🖥️</span>Control Servers</button>
            <button onclick="go('settings')"><span>⚙️</span>Update Settings</button>
          </div>
        </div>
      </div>
    </section>

    <section id="view-payments" class="pane hide"></section>
    <section id="view-orders" class="pane hide"></section>
    <section id="view-customers" class="pane hide"></section>
    <section id="view-nodes" class="pane hide"></section>
    <section id="view-codes" class="pane hide"></section>
    <section id="view-settings" class="pane hide"></section>
    <section id="view-audit" class="pane hide"></section>
  </main>

<script>
let secret = '';
let unlocked = false;
let unlocking = false;
let totpCode = '';
let curTab = 'dashboard';
let lastClaimCount = 0;
let chartDays = 7;
let cachedSeries = [];
document.getElementById('sec').value = secret;

function setRange(days, el){
  chartDays = days;
  document.querySelectorAll('.chips .chip').forEach(c => c.classList.remove('on'));
  if(el) el.classList.add('on');
  renderChart(cachedSeries);
}

function renderChart(series){
  const svg = document.getElementById('revChart');
  const slice = (series||[]).slice(-chartDays);
  if(!slice.length){ svg.innerHTML = '<text x="300" y="95" text-anchor="middle" fill="#978e7f" font-size="13">No order history yet</text>'; return; }
  const maxV = Math.max(1, ...slice.map(x => x.orders || 0));
  const w = 560, h = 130, ox = 25, oy = 155;
  const pts = slice.map((d, i) => {
    const x = ox + (slice.length === 1 ? w/2 : (i * w / (slice.length - 1)));
    const y = oy - ((d.orders || 0) / maxV) * h;
    return { x, y, d };
  });
  const line = pts.map((p,i) => (i===0?'M':'L') + p.x.toFixed(1) + ',' + p.y.toFixed(1)).join(' ');
  const area = line + ' L' + pts[pts.length-1].x.toFixed(1) + ',' + oy + ' L' + pts[0].x.toFixed(1) + ',' + oy + ' Z';
  const dots = pts.map(p => '<circle cx="'+p.x.toFixed(1)+'" cy="'+p.y.toFixed(1)+'" r="3.5" fill="#fff2cc" stroke="#d4a84f" stroke-width="1.8"><title>'+p.d.date+': '+p.d.orders+' orders ($'+(p.d.revCents/100).toFixed(2)+')</title></circle>').join('');
  svg.innerHTML = '<defs><linearGradient id="gArea" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stop-color="#d4a84f" stop-opacity="0.38"/><stop offset="100%" stop-color="#d4a84f" stop-opacity="0"/></linearGradient></defs>'
    + '<g stroke="#262016" stroke-width="1"><line x1="20" y1="25" x2="585" y2="25"/><line x1="20" y1="90" x2="585" y2="90"/><line x1="20" y1="155" x2="585" y2="155"/></g>'
    + '<text x="16" y="30" fill="#978e7f" font-size="10">'+maxV+'</text><text x="16" y="158" fill="#978e7f" font-size="10">0</text>'
    + '<path d="'+area+'" fill="url(#gArea)"/><path d="'+line+'" fill="none" stroke="#f1d38a" stroke-width="2.5"/>' + dots
    + '<text x="25" y="176" fill="#978e7f" font-size="10">'+slice[0].date+'</text>'
    + '<text x="585" y="176" text-anchor="end" fill="#978e7f" font-size="10">'+slice[slice.length-1].date+'</text>';
}

function renderMap(nodes){
  const coords = { DE:[265,68], NL:[256,64], GB:[242,63], FR:[250,74], CH:[262,74], SE:[275,52], US:[112,78], CA:[115,58], BR:[148,155], NG:[255,124], AE:[315,104], RU:[335,55], SG:[388,126], JP:[424,80], AU:[415,172] };
  const list = nodes || [];
  const mb = document.getElementById('mapBadge');
  mb.textContent = list.length ? (list.length + ' Live') : '0 Nodes';
  mb.className = 'badge ' + (list.length ? 'b-ok' : 'b-mut');
  const gN = document.getElementById('mapNodes');
  const gA = document.getElementById('mapArcs');
  gN.innerHTML = ''; gA.innerHTML = '';
  list.forEach((n, idx) => {
    const pt = coords[(n.countryCode||'').toUpperCase()] || [265 + (idx*18)%60, 75];
    gN.innerHTML += '<circle cx="'+pt[0]+'" cy="'+pt[1]+'" r="4.5"><title>'+(n.countryName||n.countryCode)+' ('+n.city+')</title></circle>';
    if(idx > 0){
      const p0 = coords[(list[0].countryCode||'').toUpperCase()] || [265,68];
      gA.innerHTML += '<path d="M'+p0[0]+','+p0[1]+' Q'+((p0[0]+pt[0])/2)+','+(Math.min(p0[1],pt[1])-20)+' '+pt[0]+','+pt[1]+'"/>';
    }
  });
}

function api(path, opts={}){
  const hdrs = { 'X-Admin-Secret': secret, 'Content-Type': 'application/json', ...(opts.headers||{}) };
  if(totpCode) hdrs['X-Admin-TOTP'] = totpCode;
  return fetch('/v2' + path, { ...opts, headers: hdrs });
}

function beep(){
  try{ const c=new (window.AudioContext||window.webkitAudioContext)(),o=c.createOscillator(); o.frequency.value=880; o.connect(c.destination); o.start(); setTimeout(()=>o.stop(),130); }catch(_){}
}

async function unlock(){
  if(unlocking) return;
  unlocked = false;
  secret = document.getElementById('sec').value.trim();
  const code = document.getElementById('totp').value.trim();
  totpCode = /^[0-9]{6}$/.test(code) ? code : '';
  if(!secret){ refreshCurrent(); return; }
  unlocking = true;
  const status = document.getElementById('lastSync');
  status.textContent = 'Checking credentials…';
  try {
    const response = await api('/admin/overview');
    if(!response.ok){
      secret = '';
      totpCode = '';
      const message = response.status === 401
        ? 'Credentials rejected (401). Check the Admin Secret. If you recently tried several times, wait 10 minutes before retrying.'
        : 'Console request failed ('+response.status+'). Try again.';
      status.textContent = message;
      if(curTab !== 'dashboard') showLocked(curTab, message);
      return;
    }
    unlocked = true;
    refreshCurrent();
  } catch (_) {
    secret = '';
    totpCode = '';
    status.textContent = 'Could not reach the console. Try again.';
  } finally {
    unlocking = false;
  }
}

function go(tab){
  curTab = tab;
  document.getElementById('sidebar').classList.remove('open');
  document.querySelectorAll('.pane').forEach(p => p.classList.add('hide'));
  document.getElementById('view-' + tab).classList.remove('hide');
  document.querySelectorAll('.nav button').forEach(b => b.classList.toggle('active', b.dataset.t === tab));
  refreshCurrent();
}

function showLocked(viewId, msg){
  const el = document.getElementById('view-' + viewId);
  if(!el) return;
  el.innerHTML = '<div class="card" style="max-width:460px">'
    + '<div class="card-h"><span>Console Locked</span><span class="badge b-warn">Auth Required</span></div>'
    + '<div class="subtitle" style="margin-bottom:12px">' + (msg || 'Enter your Admin Secret to load live data for this section.') + '</div>'
    + '<div style="display:flex;gap:8px;flex-wrap:wrap">'
    + '<input id="inlineSec" type="password" placeholder="Admin Secret" autocomplete="new-password" style="flex:1;min-width:180px" />'
    + '<button class="btn" onclick="secret=document.getElementById(\'inlineSec\').value.trim();document.getElementById(\'sec\').value=secret;unlock()">Unlock</button>'
    + '</div></div>';
}

function refreshCurrent(){
  if(!unlocked){
    document.getElementById('lastSync').textContent = 'Enter Admin Secret to unlock';
    if(curTab !== 'dashboard') showLocked(curTab);
    return;
  }
  loadOverview();
  if(curTab === 'payments') loadPayments();
  if(curTab === 'orders') loadOrders();
  if(curTab === 'customers') loadCustomers();
  if(curTab === 'nodes') loadNodes();
  if(curTab === 'codes') loadCodes();
  if(curTab === 'settings') loadSettings();
  if(curTab === 'audit') loadAudit();
}

async function loadOverview(){
  const [rOv, rCust] = await Promise.all([api('/admin/overview'), api('/admin/customers')]);
  if(!rOv.ok){
    if(rOv.status === 401){ unlocked = false; secret = ''; totpCode = ''; }
    document.getElementById('lastSync').textContent = 'Locked ('+rOv.status+')';
    return;
  }
  const ov = await rOv.json();
  document.getElementById('kUsers').textContent = ov.totalUsers;
  document.getElementById('kActive').textContent = ov.activeUsers + ' active';
  document.getElementById('kClaims').textContent = ov.pendingClaims;
  document.getElementById('kNodes').textContent = ov.totalNodes;
  document.getElementById('kRev').textContent = '$' + (ov.revenueUsdCents/100).toFixed(2);
  document.getElementById('bellCount').textContent = ov.pendingClaims;
  document.getElementById('navBadge').textContent = ov.pendingClaims ? ' ('+ov.pendingClaims+')' : '';
  document.title = ov.pendingClaims ? '('+ov.pendingClaims+') NEVERDARK Console' : 'NEVERDARK · Owner Console';
  if(ov.pendingClaims > lastClaimCount) beep();
  lastClaimCount = ov.pendingClaims;
  document.getElementById('lastSync').textContent = 'Updated: ' + new Date().toISOString().slice(11,19) + ' UTC';
  window._lastAudit = ov.audit || [];
  cachedSeries = ov.dailySeries || [];
  renderChart(cachedSeries);
  renderMap(ov.nodes || []);

  if(rCust.ok){
    const cd = await rCust.json();
    const rows = (cd.customers||[]).slice(0,5).map(u => {
      const act = u.daysRemaining > 0;
      return '<tr><td><span class="avatar">'+u.last4.slice(0,2)+'</span><code>...'+u.last4+'</code></td>'
        +'<td><span class="badge b-mut">'+(u.planCode||'TRIAL')+'</span></td>'
        +'<td><span class="badge '+(act?'b-ok':'b-mut')+'">'+(act?'● Active':'● Expired')+'</span></td>'
        +'<td>'+u.daysRemaining+'d</td></tr>';
    }).join('');
    document.getElementById('recentUsersBody').innerHTML = rows || '<tr><td colspan="4" class="subtitle">No users yet</td></tr>';
  }
}

function esc(s){ return String(s==null?'':s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;').replace(/'/g,'&#39;'); }

async function loadPayments(){
  const [rC, rU, rS, rN] = await Promise.all([api('/admin/claims'), api('/admin/unmatched'), api('/admin/summary'), api('/admin/notifications')]);
  let notifAlert = '';
  if(rN.ok){
    const nd = await rN.json().catch(() => ({}));
    const failedCount = nd.count || 0;
    if(failedCount > 0){
      notifAlert = '<div class="card" style="margin-bottom:14px;border:1px solid var(--bad)"><div class="card-h"><span>Notification failures ('+failedCount+')</span></div><div class="subtitle">These messages never reached their recipient. Check TELEGRAM_ADMIN_CHAT_ID and the bot token, then resend from the order.</div></div>';
      if(failedCount > (window._notifCount || 0)) beep();
    }
    window._notifCount = failedCount;
  }
  if(!rC.ok){ showLocked('payments', 'Locked ('+rC.status+'). Check your Admin Secret.'); return; }
  const cd = await rC.json(), ud = await rU.json(), sd = await rS.json();
  const claimList = Array.isArray(cd) ? cd : (cd.claims||[]);
  const unmList = Array.isArray(ud) ? ud : (ud.unmatched||[]);
  const claims = claimList.map(c => {
    const o = c.order || c;
    const flags = [
      c.lateClaim ? '<span class="badge b-bad">LATE</span>' : '',
      c.ambiguous ? '<span class="badge b-bad">AMBIGUOUS</span>' : '',
      c.linkedUnmatchedId ? '<span class="badge b-ok">MATCHED</span>' : ''
    ].join('');
    return '<div class="claim-card"><div style="display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px">'
      +'<div><b>'+esc(o.code)+'</b> · '+esc(o.plan)+' · '+esc((o.way||'').toUpperCase())+' '+flags+'</div>'
      +'<div style="font-size:18px;font-weight:800;color:var(--gold2)">'+esc(c.amount||o.amount)+' '+esc(o.currency)+'</div></div>'
      +'<div class="subtitle">Note: <code>'+esc(c.claimNote||'—')+'</code></div>'
      +'<div class="look">'+esc(c.whatToLook||'')+'</div>'
      +'<div style="display:flex;gap:8px;flex-wrap:wrap">'
      +'<button class="btn" onclick="confirmOrder(\''+esc(o.id)+'\',\''+esc(o.code)+'\','+Number(o.totalMinor||o.amountMinor||0)+')">Confirm</button>'
      +'<button class="btn sec" onclick="partialOrder(\''+esc(o.id)+'\',\''+esc(o.code)+'\')">Confirm Partial</button>'
      +'<button class="btn bad" onclick="rejectOrder(\''+esc(o.id)+'\',\''+esc(o.code)+'\')">Reject</button>'
      +'</div></div>';
  }).join('');

  const unm = unmList.map(u => '<div class="claim-card" style="display:flex;justify-content:space-between"><div><b>'+esc((u.way||'').toUpperCase())+'</b> · '+esc(u.amountMinor)+' · <code>'+esc(u.reference)+'</code></div>'+(u.matchedOrderID?'<span class="badge b-ok">Matched</span>':'<span class="badge b-warn">Unmatched</span>')+'</div>').join('');
  document.getElementById('view-payments').innerHTML = notifAlert +
    '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Pending Claims ('+claimList.length+')</span><button class="btn sec" onclick="dlCsv()">Download Ledger CSV</button></div>'
    +(claims || '<div class="subtitle">No pending claims right now.</div>')+'</div>'
    +'<div class="card"><div class="card-h"><span>Unmatched Payments Inbox · Summary ('+esc(sd.date||'')+')</span></div>'
    +'<div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:10px">'
    +'<select id="uWay"><option value="usdt">USDT</option><option value="sbp">SBP</option><option value="ngn">NGN</option></select>'
    +'<input id="uAmt" type="number" placeholder="Minor units" /><input id="uRef" placeholder="Reference / time" />'
    +'<button class="btn" onclick="addUnm()">Add Payment</button></div><div id="uCand"></div>'+unm+'</div>';
}

async function confirmOrder(id, code, totalMinor){
  if(!confirm('Confirm '+code+'?')) return;
  const r = await api('/admin/orders/'+encodeURIComponent(id)+'/confirm', {method:'POST', body:JSON.stringify({receivedMinor:Number(totalMinor||0)})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Confirm failed: '+r.status)); return; }
  refreshCurrent();
}
async function partialOrder(id, code){
  const raw = prompt('Received minor units for '+code+':'); if(!raw) return;
  const credit = confirm('Credit proportional days now?');
  const r = await api('/admin/orders/'+encodeURIComponent(id)+'/confirm-partial', {method:'POST', body:JSON.stringify({receivedMinor:Number(raw), creditDays:credit})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Partial confirm failed: '+r.status)); return; }
  refreshCurrent();
}
async function rejectOrder(id, code){
  const reason = prompt('Reject reason for '+code+':', 'Not found'); if(!reason) return;
  const r = await api('/admin/orders/'+encodeURIComponent(id)+'/reject', {method:'POST', body:JSON.stringify({reason})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Reject failed: '+r.status)); return; }
  refreshCurrent();
}
async function addUnm(){
  const r = await api('/admin/unmatched',{method:'POST',body:JSON.stringify({way:document.getElementById('uWay').value, amountMinor:Number(document.getElementById('uAmt').value), reference:document.getElementById('uRef').value})});
  const d = await r.json().catch(()=>({}));
  if(!r.ok){ alert(d.message||d.error||('Add failed: '+r.status)); return; }
  const uid = (d.unmatched && d.unmatched.id) || (d.payment && d.payment.id) || '';
  document.getElementById('uCand').innerHTML = (d.candidates||[]).map(o=>'<button class="btn" onclick="matchUnm(\''+esc(uid)+'\',\''+esc(o.id)+'\')">Match &amp; Confirm '+esc(o.code)+'</button>').join(' ') || '<span class="subtitle">Saved.</span>';
}
async function matchUnm(uid, oid){
  const r = await api('/admin/unmatched/'+encodeURIComponent(uid)+'/match',{method:'POST',body:JSON.stringify({orderId:oid})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Match failed: '+r.status)); return; }
  loadPayments();
}
async function dlCsv(){ const r=await api('/admin/ledger.csv'); const a=document.createElement('a'); a.href=URL.createObjectURL(new Blob([await r.text()],{type:'text/csv'})); a.download='neverdark-ledger.csv'; a.click(); }

async function loadOrders(){
  const r = await api('/admin/orders'); if(!r.ok){ showLocked('orders', 'Locked ('+r.status+').'); return; } const d = await r.json();
  const rows = (d.orders||[]).map(o => '<tr><td><b>'+esc(o.code)+'</b></td><td><code>...'+esc(o.accountLast4)+'</code></td><td>'+esc(o.plan)+' · '+esc(o.way)+'</td><td><b>'+esc(o.amount)+' '+esc(o.currency)+'</b></td><td><span class="badge b-mut">'+esc(o.status)+'</span></td><td>'
    +(o.status==='expired'||o.status==='rejected'?'<button class="btn" onclick="confirmOrder(\''+esc(o.id)+'\',\''+esc(o.code)+'\','+Number(o.totalMinor||0)+')">Confirm Late</button> ':'')
    +(o.status==='active'?'<button class="btn bad" onclick="refundOrder(\''+esc(o.id)+'\',\''+esc(o.code)+'\')">Refund</button>':'')+'</td></tr>').join('');
  document.getElementById('view-orders').innerHTML = '<div class="card"><div class="card-h"><span>All Subscriptions &amp; Orders</span></div><table><thead><tr><th>Code</th><th>User</th><th>Plan</th><th>Amount</th><th>Status</th><th>Action</th></tr></thead><tbody>'+rows+'</tbody></table></div>';
}
async function refundOrder(id, code){
  const reason=prompt('Refund reason for '+code+':'); if(!reason) return;
  const review = await api('/admin/orders/'+encodeURIComponent(id)+'/refund-review',{method:'POST',body:JSON.stringify({reason, decision:'preserve_entitlement', externalConfirmed:false})});
  if(!review.ok){ const e=await review.json().catch(()=>({})); alert(e.message||e.error||('Review failed: '+review.status)); return; }
  const ref = prompt('External refund reference for '+code+' (SBP/bank payment id). The refund is only completed with it:');
  if(!ref){ alert('Review saved. '+code+' stays in review_required until you complete it with an external reference.'); loadOrders(); return; }
  if(!confirm('Mark '+code+' REFUNDED against external reference '+ref+'? The ledger is reversed and the entitlement is preserved.')) return;
  const done = await api('/admin/orders/'+encodeURIComponent(id)+'/refund-review',{method:'POST',body:JSON.stringify({reason, externalRef:ref, decision:'preserve_entitlement', externalConfirmed:true})});
  if(!done.ok){ const e=await done.json().catch(()=>({})); alert(e.message||e.error||('Refund failed: '+done.status)); return; }
  loadOrders();
}

async function loadCustomers(){
  const q = document.getElementById('custQ')?.value || '';
  const r = await api('/admin/customers?q='+encodeURIComponent(q)); if(!r.ok){ showLocked('customers', 'Locked ('+r.status+').'); return; } const d = await r.json();
  const rows = (d.customers||[]).map(u => '<tr><td><code>...'+esc(u.last4)+'</code></td><td>'+esc(u.planCode)+'</td><td>'+esc(u.revoked?'Revoked':(u.daysRemaining>0?'Active':'Expired'))+'</td><td>'+esc(u.daysRemaining)+'d</td><td>'+esc(u.devicesCount)+'/'+esc(u.deviceAllowance||1)+'</td><td style="display:flex;gap:6px;flex-wrap:wrap"><button class="btn sec" onclick="openCust(\''+esc(u.last4)+'\')">Open</button><button class="btn sec" onclick="quickAdj(\''+esc(u.last4)+'\',7)">+7d</button><button class="btn sec" onclick="quickAdj(\''+esc(u.last4)+'\',-7)">-7d</button><button class="btn sec" onclick="adjDays(\''+esc(u.last4)+'\')">+/- Days</button><button class="btn bad" onclick="resetDev(\''+esc(u.last4)+'\')">Reset Devices</button><button class="btn bad" onclick="revokeCust(\''+esc(u.last4)+'\')">Revoke Key</button></td></tr>').join('');
  document.getElementById('view-customers').innerHTML = '<div class="card"><div class="card-h"><span>Users</span><div style="display:flex;gap:6px"><input id="custQ" value="'+esc(q)+'" placeholder="Last 4 of key"/><button class="btn" onclick="loadCustomers()">Search</button></div></div><table><thead><tr><th>Key</th><th>Plan</th><th>Status</th><th>Days</th><th>Devices</th><th>Actions</th></tr></thead><tbody>'+rows+'</tbody></table></div><div id="custDetail"></div>';
}
async function openCust(l4){
  const r = await api('/admin/customers/'+encodeURIComponent(l4));
  const d = await r.json().catch(()=>({}));
  if(!r.ok){ alert(d.message||d.error||('Load failed: '+r.status)); return; }
  const evs = (d.entitlementEvents||[]).slice(-15).reverse().map(e => '<tr><td>'+esc((e.at||'').slice(0,19).replace('T',' '))+'</td><td>'+esc(e.kind)+'</td><td>'+esc(e.daysDelta||0)+'</td><td>'+esc(e.actor)+'</td><td>'+esc(e.reason||'')+'</td></tr>').join('');
  document.getElementById('custDetail').innerHTML = '<div class="card" style="margin-top:12px"><div class="card-h"><span>Account ...'+esc(d.last4)+' · '+esc(d.planCode)+' ('+esc(d.devicesCount)+'/'+esc(d.deviceAllowance)+')</span></div><div class="subtitle">Status: '+esc(d.status)+' · Expires: '+esc(d.expiresAt)+' · Trial claimed: '+esc(d.trialClaimed)+'</div><table style="margin-top:8px"><thead><tr><th>Time</th><th>Kind</th><th>Days</th><th>Actor</th><th>Reason</th></tr></thead><tbody>'+(evs||'<tr><td colspan="5" class="subtitle">No events yet.</td></tr>')+'</tbody></table></div>';
}
async function quickAdj(l4, days){
  const reason = prompt('Reason for '+(days>0?'+':'')+days+'d on ...'+l4+':', 'Owner adjustment'); if(!reason) return;
  const r = await api('/admin/customers/'+encodeURIComponent(l4)+'/adjust',{method:'POST',body:JSON.stringify({days:Number(days),reason})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Adjustment failed: '+r.status)); return; }
  loadCustomers();
}
async function adjDays(l4){
  const d=prompt('Days (+/-) for ...'+l4+':','30'); if(!d)return;
  const reason=prompt('Reason:','Support'); if(!reason)return;
  const r = await api('/admin/customers/'+encodeURIComponent(l4)+'/adjust',{method:'POST',body:JSON.stringify({days:Number(d),reason})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Adjustment failed: '+r.status)); return; }
  loadCustomers();
}
async function resetDev(l4){
  if(!confirm('Reset devices for ...'+l4+'?'))return;
  const r = await api('/admin/customers/'+encodeURIComponent(l4)+'/reset-devices',{method:'POST',body:'{}'});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Reset failed: '+r.status)); return; }
  loadCustomers();
}
async function revokeCust(l4){
  const c = prompt('Type '+l4+' to revoke this key:',''); if(c!==l4) return;
  const r = await api('/admin/customers/'+encodeURIComponent(l4)+'/revoke',{method:'POST',body:JSON.stringify({confirm:c})});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Revoke failed: '+r.status)); return; }
  loadCustomers();
}

async function loadNodes(){
  const [r, rTel] = await Promise.all([api('/admin/nodes'), fetch('/v1/admin/telemetry', {headers:{'X-Admin-Secret': secret, ...(totpCode ? {'X-Admin-TOTP': totpCode} : {})}})]);
  if(!r.ok){ showLocked('nodes', 'Locked ('+r.status+').'); return; }
  const d = await r.json();
  let telHtml = '';
  if(rTel.ok){
    const t = await rTel.json();
    const rxMb = ((t.totalRxBytes||0)/(1024*1024)).toFixed(2);
    const txMb = ((t.totalTxBytes||0)/(1024*1024)).toFixed(2);
    const evRows = (t.recentEvents||[]).slice(-10).reverse().map(e => '<tr><td>'+new Date(e.ts).toISOString().slice(11,19)+'</td><td>'+e.country+'</td><td><code>'+e.rung+'</code></td><td>'+e.state+'</td><td>'+e.rtt+'ms</td><td>'+(e.error_code||'—')+'</td></tr>').join('');
    telHtml = '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Live Sessions, Bandwidth &amp; Telemetry</span><span class="badge b-ok">Active Sessions: '+(t.activeSessions||0)+' · Rx '+rxMb+' MB / Tx '+txMb+' MB</span></div><table><thead><tr><th>Time</th><th>Country</th><th>Rung</th><th>State</th><th>RTT</th><th>Code</th></tr></thead><tbody>'+(evRows||'<tr><td colspan="6" class="subtitle">No telemetry events yet.</td></tr>')+'</tbody></table></div>';
  }
  document.getElementById('view-nodes').innerHTML = telHtml + '<div class="card"><div class="card-h"><span>VPN Exit Nodes (vless://, trojan://, ss://)</span><button class="btn" onclick="saveNodes()">Save Nodes</button></div><textarea id="nodesJson" style="width:100%;height:300px;font-family:monospace">'+JSON.stringify(d.nodes||[],null,2)+'</textarea></div>';
}
async function saveNodes(){ try{ const nodes=JSON.parse(document.getElementById('nodesJson').value); const r=await api('/admin/nodes',{method:'POST',body:JSON.stringify({nodes})}); if(r.ok) alert('Nodes updated!'); }catch(e){ alert('Invalid JSON: '+e); } }

async function loadCodes(){
  const r = await api('/admin/codes'); if(!r.ok){ showLocked('codes', 'Locked ('+r.status+').'); return; } const d = await r.json();
  const rows = (d.codes||[]).map(c => '<tr><td><code>'+c.id+'</code></td><td>'+c.kind+'</td><td>'+c.days+'d</td><td>'+(c.voidedAt?'<span class="badge b-bad">VOID</span>':(c.usedAt?'<span class="badge b-mut">USED (...'+c.usedLast4+')</span>':'<span class="badge b-ok">ACTIVE</span>'))+'</td><td>'+(!c.usedAt&&!c.voidedAt?'<button class="btn bad" onclick="voidCode(\''+c.id+'\')">Void</button>':'')+'</td></tr>').join('');
  document.getElementById('view-codes').innerHTML = '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Create Trial / Gift / Reseller Codes</span></div><div style="display:flex;gap:8px;flex-wrap:wrap"><select id="cKind"><option value="trial">Trial (3d)</option><option value="gift">Gift (30d)</option><option value="reseller">Reseller</option></select><input id="cDays" type="number" value="3" style="width:80px"/><input id="cCnt" type="number" value="1" style="width:80px"/><button class="btn" onclick="genCodes()">Generate</button></div><pre id="newCodes" style="color:var(--ok);margin:8px 0 0;white-space:pre-wrap"></pre></div><div class="card"><table><thead><tr><th>ID</th><th>Kind</th><th>Days</th><th>Status</th><th>Action</th></tr></thead><tbody>'+rows+'</tbody></table></div>';
}
async function genCodes(){ const r=await api('/admin/codes',{method:'POST',body:JSON.stringify({kind:document.getElementById('cKind').value,days:Number(document.getElementById('cDays').value),count:Number(document.getElementById('cCnt').value)})}); const d=await r.json(); await loadCodes(); document.getElementById('newCodes').textContent='COPY NOW (shown once):\n'+(d.codes||[]).join('\n'); }
async function voidCode(id){ await api('/admin/codes/'+id+'/void',{method:'POST',body:'{}'}); loadCodes(); }

async function loadSettings(){
  const r = await api('/admin/settings'); if(!r.ok){ showLocked('settings', 'Locked ('+r.status+').'); return; } const s = await r.json();
  window._set = s;
  const cat = await fetch('/v3/checkout/catalog').then(x => x.ok ? x.json() : {tiers:[]}).catch(() => ({tiers:[]}));
  const priceRows = (cat.tiers||[]).map(t => '<tr><td>'+esc(t.devices)+'</td><td><b>'+(((t.prices&&t.prices.RUB)||0)/100).toFixed(2)+' RUB</b></td></tr>').join('');
  const d = (s.details && s.details.sbp) || {};
  const on = !!(s.waysOn && s.waysOn.sbp);
  const cap = (s.dailyCapOrders && s.dailyCapOrders.sbp) || 0;
  document.getElementById('view-settings').innerHTML =
    '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Price table · 1 month · RUB</span></div>'
    +'<table><thead><tr><th>Devices</th><th>Price</th></tr></thead><tbody>'+(priceRows||'<tr><td colspan="2" class="subtitle">Catalog unavailable.</td></tr>')+'</tbody></table>'
    +'<div class="subtitle" style="margin-top:8px">Prices come from the server price table and the live catalog: 1 month only, RUB only. 6- and 12-month plans are coming soon. Change a price in the price table, not here.</div></div>'
    +'<div class="card"><div class="card-h"><span>SBP receiving details</span><button class="btn" onclick="saveSettings()">Save &amp; Apply Now</button></div>'
    +'<div style="display:flex;gap:10px;flex-wrap:wrap;margin-bottom:10px">'
    +'<label>SBP phone<br/><input id="sbpPhone" value="'+esc(d.phone||'')+'" placeholder="+7..."/></label>'
    +'<label>Bank<br/><input id="sbpBank" value="'+esc(d.bank||'')+'"/></label>'
    +'<label>Recipient<br/><input id="sbpRecipient" value="'+esc(d.recipient||'')+'"/></label></div>'
    +'<div style="display:flex;gap:10px;flex-wrap:wrap;align-items:center">'
    +'<label><input id="sbpOn" type="checkbox" '+(on?'checked':'')+'/> Accept SBP</label>'
    +'<label>Daily cap<br/><input id="sbpCap" type="number" min="0" value="'+esc(cap)+'" style="width:90px"/></label>'
    +'<label>Window (min)<br/><input id="setWindow" type="number" min="10" max="240" value="'+esc(s.windowMin||60)+'" style="width:90px"/></label>'
    +'<label>Extend (min)<br/><input id="setExtend" type="number" min="0" value="'+esc(s.extendMin||0)+'" style="width:90px"/></label>'
    +'<label>Claimed hold (h)<br/><input id="setHold" type="number" min="1" value="'+esc(s.claimedHoldHours||72)+'" style="width:90px"/></label>'
    +'<label>TZ<br/><input id="setTz" value="'+esc(s.tz||'UTC')+'" style="width:90px"/></label></div>'
    +'<div class="subtitle" style="margin-top:10px">SBP stays disabled until both the phone and the recipient are filled in; the catalog only lists SBP when they are set.</div></div>';
}
async function saveSettings(){
  const s = window._set || {};
  const phone = document.getElementById('sbpPhone').value.trim();
  const bank = document.getElementById('sbpBank').value.trim();
  const recipient = document.getElementById('sbpRecipient').value.trim();
  const on = document.getElementById('sbpOn').checked;
  const cap = Number(document.getElementById('sbpCap').value || 0);
  const win = Number(document.getElementById('setWindow').value || 0);
  const ext = Number(document.getElementById('setExtend').value || 0);
  const hold = Number(document.getElementById('setHold').value || 0);
  const tz = document.getElementById('setTz').value.trim();
  if(on && (!phone || !recipient)){ alert('SBP needs both a phone and a recipient before it can be enabled.'); return; }
  if(!(cap >= 0)){ alert('Daily cap must be 0 or more.'); return; }
  if(!(win >= 10 && win <= 240)){ alert('Window must be between 10 and 240 minutes.'); return; }
  if(!(ext >= 0)){ alert('Extend must be 0 or more minutes.'); return; }
  if(!(hold >= 1)){ alert('Claimed hold must be at least 1 hour.'); return; }
  if(!tz){ alert('Timezone is required.'); return; }
  const cat = await fetch('/v3/checkout/catalog').then(x => x.ok ? x.json() : {tiers:[]}).catch(() => ({tiers:[]}));
  const tierPrices = Object.assign({}, s.tierPrices || {});
  (cat.tiers||[]).forEach(t => { tierPrices[t.devices] = Object.assign({}, tierPrices[t.devices] || {}, { '1m': Object.assign({}, (tierPrices[t.devices]||{})['1m'] || {}, { sbp: (t.prices&&t.prices.RUB)||0 }) }); });
  const body = {
    prices: s.prices || {},
    waysOn: Object.assign({}, s.waysOn || {}, { sbp: on }),
    dailyCapOrders: Object.assign({}, s.dailyCapOrders || {}, { sbp: cap }),
    details: Object.assign({}, s.details || {}, { sbp: { phone: phone, bank: bank, recipient: recipient } }),
    tierPrices: tierPrices,
    windowMin: win, extendMin: ext, claimedHoldHours: hold, tz: tz
  };
  const r = await api('/admin/settings',{method:'PUT',body:JSON.stringify(body)});
  if(!r.ok){ const e=await r.json().catch(()=>({})); alert(e.message||e.error||('Save failed: '+r.status)); return; }
  alert('Settings applied.');
  loadSettings();
}

function loadAudit(){
  if(!secret){ showLocked('audit'); return; }
  const rows = (window._lastAudit||[]).map(a => '<tr><td>'+new Date(a.at).toISOString().slice(0,19).replace('T',' ')+'</td><td><b>'+a.actor+'</b></td><td>'+a.action+'</td><td><code>'+a.target+'</code></td><td>'+a.detail+'</td></tr>').join('');
  document.getElementById('view-audit').innerHTML = '<div class="card"><div class="card-h"><span>Audit Logs</span></div><table><thead><tr><th>Time</th><th>Actor</th><th>Action</th><th>Target</th><th>Detail</th></tr></thead><tbody>'+(rows||'<tr><td colspan="5" class="subtitle">No audit entries yet.</td></tr>')+'</tbody></table></div>';
}

setInterval(() => { if(unlocked && !unlocking) loadOverview(); }, 10000);
</script>
</body>
</html>`
