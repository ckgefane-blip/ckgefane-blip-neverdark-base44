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

async function loadPayments(){
  const [rC, rU, rS] = await Promise.all([api('/admin/claims'), api('/admin/unmatched'), api('/admin/summary')]);
  if(!rC.ok){ showLocked('payments', 'Locked ('+rC.status+'). Check your Admin Secret.'); return; }
  const cd = await rC.json(), ud = await rU.json(), sd = await rS.json();
  const claims = (cd.claims||[]).map(c => {
    const o = c.order;
    const flags = [
      c.lateClaim ? '<span class="badge b-bad">LATE</span>' : '',
      c.ambiguous ? '<span class="badge b-bad">AMBIGUOUS</span>' : '',
      c.linkedUnmatchedId ? '<span class="badge b-ok">MATCHED</span>' : ''
    ].join('');
    return '<div class="claim-card"><div style="display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px">'
      +'<div><b>'+o.code+'</b> · '+o.plan+' · '+o.way.toUpperCase()+' '+flags+'</div>'
      +'<div style="font-size:18px;font-weight:800;color:var(--gold2)">'+c.amount+' '+o.currency+'</div></div>'
      +'<div class="subtitle">Note: <code>'+(c.claimNote||'—')+'</code></div>'
      +'<div class="look">'+c.whatToLook+'</div>'
      +'<div style="display:flex;gap:8px;flex-wrap:wrap">'
      +'<button class="btn" onclick="confirmOrder(\''+o.id+'\',\''+o.code+'\','+o.totalMinor+')">Confirm</button>'
      +'<button class="btn sec" onclick="partialOrder(\''+o.id+'\',\''+o.code+'\')">Confirm Partial</button>'
      +'<button class="btn bad" onclick="rejectOrder(\''+o.id+'\',\''+o.code+'\')">Reject</button>'
      +'</div></div>';
  }).join('');

  const unm = (ud.unmatched||[]).map(u => '<div class="claim-card" style="display:flex;justify-content:space-between"><div><b>'+u.way.toUpperCase()+'</b> · '+u.amountMinor+' · <code>'+u.reference+'</code></div>'+(u.matchedOrderID?'<span class="badge b-ok">Matched</span>':'<span class="badge b-warn">Unmatched</span>')+'</div>').join('');
  document.getElementById('view-payments').innerHTML =
    '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Pending Claims ('+(cd.claims||[]).length+')</span><button class="btn sec" onclick="dlCsv()">Download Ledger CSV</button></div>'
    +(claims || '<div class="subtitle">No pending claims right now.</div>')+'</div>'
    +'<div class="card"><div class="card-h"><span>Unmatched Payments Inbox · Summary ('+sd.date+')</span></div>'
    +'<div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:10px">'
    +'<select id="uWay"><option value="usdt">USDT</option><option value="sbp">SBP</option><option value="ngn">NGN</option></select>'
    +'<input id="uAmt" type="number" placeholder="Minor units" /><input id="uRef" placeholder="Reference / time" />'
    +'<button class="btn" onclick="addUnm()">Add Payment</button></div><div id="uCand"></div>'+unm+'</div>';
}

async function confirmOrder(id, code, totalMinor){
  if(!confirm('Confirm '+code+'?')) return;
  await api('/admin/orders/'+id+'/confirm', {method:'POST', body:JSON.stringify({receivedMinor:totalMinor})});
  refreshCurrent();
}
async function partialOrder(id, code){
  const raw = prompt('Received minor units for '+code+':'); if(!raw) return;
  const credit = confirm('Credit proportional days now?');
  await api('/admin/orders/'+id+'/confirm-partial', {method:'POST', body:JSON.stringify({receivedMinor:Number(raw), creditDays:credit})});
  refreshCurrent();
}
async function rejectOrder(id, code){
  const reason = prompt('Reject reason for '+code+':', 'Not found'); if(!reason) return;
  await api('/admin/orders/'+id+'/reject', {method:'POST', body:JSON.stringify({reason})});
  refreshCurrent();
}
async function addUnm(){
  const r = await api('/admin/unmatched',{method:'POST',body:JSON.stringify({way:document.getElementById('uWay').value, amountMinor:Number(document.getElementById('uAmt').value), reference:document.getElementById('uRef').value})});
  const d = await r.json();
  document.getElementById('uCand').innerHTML = (d.candidates||[]).map(o=>'<button class="btn" onclick="matchUnm(\''+d.payment.id+'\',\''+o.id+'\')">Match &amp; Confirm '+o.code+'</button>').join(' ') || '<span class="subtitle">Saved.</span>';
}
async function matchUnm(uid, oid){ await api('/admin/unmatched/'+uid+'/match',{method:'POST',body:JSON.stringify({orderId:oid})}); loadPayments(); }
async function dlCsv(){ const r=await api('/admin/ledger.csv'); const a=document.createElement('a'); a.href=URL.createObjectURL(new Blob([await r.text()],{type:'text/csv'})); a.download='neverdark-ledger.csv'; a.click(); }

async function loadOrders(){
  const r = await api('/admin/orders'); if(!r.ok){ showLocked('orders', 'Locked ('+r.status+').'); return; } const d = await r.json();
  const rows = (d.orders||[]).map(o => '<tr><td><b>'+o.code+'</b></td><td><code>...'+o.accountLast4+'</code></td><td>'+o.plan+' · '+o.way+'</td><td><b>'+o.amount+' '+o.currency+'</b></td><td><span class="badge b-mut">'+o.status+'</span></td><td>'
    +(o.status==='expired'||o.status==='rejected'?'<button class="btn" onclick="confirmOrder(\''+o.id+'\',\''+o.code+'\','+o.totalMinor+')">Confirm Late</button> ':'')
    +(o.status==='active'?'<button class="btn bad" onclick="refundOrder(\''+o.id+'\',\''+o.code+'\')">Refund</button>':'')+'</td></tr>').join('');
  document.getElementById('view-orders').innerHTML = '<div class="card"><div class="card-h"><span>All Subscriptions &amp; Orders</span></div><table><thead><tr><th>Code</th><th>User</th><th>Plan</th><th>Amount</th><th>Status</th><th>Action</th></tr></thead><tbody>'+rows+'</tbody></table></div>';
}
async function refundOrder(id, code){ const reason=prompt('Refund reason for '+code+':','Refund'); if(!reason)return; await api('/admin/orders/'+id+'/refund',{method:'POST',body:JSON.stringify({reason})}); loadOrders(); }

async function loadCustomers(){
  const q = document.getElementById('custQ')?.value || '';
  const r = await api('/admin/customers?q='+encodeURIComponent(q)); if(!r.ok){ showLocked('customers', 'Locked ('+r.status+').'); return; } const d = await r.json();
  const rows = (d.customers||[]).map(u => '<tr><td><code>...'+u.last4+'</code></td><td>'+u.planCode+'</td><td>'+u.daysRemaining+'d</td><td>'+u.devicesCount+'/3</td><td style="display:flex;gap:6px"><button class="btn sec" onclick="adjDays(\''+u.last4+'\')">+/- Days</button><button class="btn bad" onclick="resetDev(\''+u.last4+'\')">Reset Devices</button></td></tr>').join('');
  document.getElementById('view-customers').innerHTML = '<div class="card"><div class="card-h"><span>Users</span><div style="display:flex;gap:6px"><input id="custQ" value="'+q+'" placeholder="Last 4 of key"/><button class="btn" onclick="loadCustomers()">Search</button></div></div><table><thead><tr><th>Key</th><th>Plan</th><th>Days</th><th>Devices</th><th>Actions</th></tr></thead><tbody>'+rows+'</tbody></table></div>';
}
async function adjDays(l4){ const d=prompt('Days (+/-) for ...'+l4+':','30'); if(!d)return; const reason=prompt('Reason:','Support'); if(!reason)return; await api('/admin/customers/'+l4+'/adjust',{method:'POST',body:JSON.stringify({days:Number(d),reason})}); loadCustomers(); }
async function resetDev(l4){ if(!confirm('Reset devices for ...'+l4+'?'))return; await api('/admin/customers/'+l4+'/reset-devices',{method:'POST',body:'{}'}); loadCustomers(); }

async function loadNodes(){
  const [r, rTel] = await Promise.all([api('/admin/nodes'), fetch('/v1/admin/telemetry', {headers:{'X-Admin-Secret': secret}})]);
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

const SET_CUR = [{c:'RUB',dec:2},{c:'USD',dec:2},{c:'NGN',dec:2},{c:'USDT',dec:6}];
const SET_WAYS = [{w:'usdt',cur:'USDT',scale:6,show:3},{w:'sbp',cur:'RUB',scale:2,show:2},{w:'ngn',cur:'NGN',scale:0,show:0}];
const SET_DEV_PLANS = [{code:'solo',name:'Solo',devices:1},{code:'plus',name:'Plus',devices:3},{code:'family',name:'Family',devices:5},{code:'max',name:'Max',devices:10}];
const SET_DUR_PLANS = [{code:'1m',name:'1 month'},{code:'6m',name:'6 months'},{code:'12m',name:'12 months'}];
const SET_FIELDS = {
  usdt: [['bybit_uid','Bybit UID']],
  sbp: [['phone','Phone'],['bank','Bank'],['recipient','Recipient']],
  ngn: [['bank','Bank name'],['account_number','Account number'],['account_name','Account name']]
};
let settingsRaw = null;

// "149.99" -> minor units for the given scale; -1 when it is not a number.
function setMinor(str, scale){
  const s = String(str == null ? '' : str).trim().replace(',', '.');
  if(!s) return 0;
  if(!/^[0-9]+(\.[0-9]+)?$/.test(s)) return -1;
  const parts = s.split('.');
  const frac = ((parts[1] || '') + '0000000000').slice(0, scale);
  return Number(parts[0]) * Math.pow(10, scale) + (scale ? Number(frac) : 0);
}
function setMajor(minor, scale, show){
  if(!minor) return '';
  return (minor / Math.pow(10, scale)).toFixed(show);
}
function setPriceInput(plan, key, minor, scale, show){
  return '<input data-kind="price" data-plan="'+plan+'" data-key="'+key+'" data-scale="'+scale+'" value="'+setMajor(minor, scale, show)+'" placeholder="—" style="width:110px" inputmode="decimal" />';
}

async function loadSettings(){
  const view = document.getElementById('view-settings');
  const r = await api('/admin/settings');
  if(!r.ok){ showLocked('settings', 'Could not load settings ('+r.status+').'); return; }
  const s = await r.json();
  settingsRaw = s;
  const prices = s.prices || {};
  const waysOn = s.waysOn || {};
  const details = s.details || {};

  let html = '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Prices</span><button class="btn" onclick="saveSettings()">Save &amp; Apply Now</button></div>'
    + '<div class="subtitle" style="margin-bottom:10px">Enter the price in the currency itself (149.99 RUB, 3.00 USDT). Leave a field empty to keep a combination unpriced: the landing page then answers Coming Soon instead of selling it. Nothing is converted between currencies.</div>'
    + '<table><thead><tr><th>Device plan</th>' + SET_CUR.map(c => '<th>'+c.c+'</th>').join('') + '</tr></thead><tbody>';
  SET_DEV_PLANS.forEach(p => {
    html += '<tr><td><b>'+p.name+'</b> · '+p.devices+' dev</td>' + SET_CUR.map(c => '<td>'+setPriceInput(p.code, c.c, (prices[p.code]||{})[c.c] || 0, c.dec, 2)+'</td>').join('') + '</tr>';
  });
  html += '</tbody></table>'
    + '<div class="subtitle" style="margin:16px 0 8px">App duration plans (Flutter app): priced per payment way. A way can only be switched on when all three of its prices are set.</div>'
    + '<table><thead><tr><th>Plan</th>' + SET_WAYS.map(w => '<th>'+w.cur+' · '+w.w+'</th>').join('') + '</tr></thead><tbody>';
  SET_DUR_PLANS.forEach(p => {
    html += '<tr><td><b>'+p.name+'</b></td>' + SET_WAYS.map(w => '<td>'+setPriceInput(p.code, w.w, (prices[p.code]||{})[w.w] || 0, w.scale, w.show)+'</td>').join('') + '</tr>';
  });
  html += '</tbody></table></div>';

  html += '<div class="card" style="margin-bottom:14px"><div class="card-h"><span>Receiving details</span></div>'
    + '<div class="subtitle" style="margin-bottom:10px">A method is offered to customers only when it is switched on here and its details are filled in. These are the exact details the order screen shows.</div>';
  SET_WAYS.forEach(w => {
    const d = details[w.w] || {};
    html += '<div style="padding:10px 0;border-top:1px solid rgba(255,255,255,.07)">'
      + '<label style="display:flex;align-items:center;gap:8px;font-weight:700;margin-bottom:8px"><input type="checkbox" data-way="'+w.w+'" '+(waysOn[w.w]?'checked':'')+' /> '+w.cur+' · '+w.w.toUpperCase()+'</label>'
      + '<div style="display:flex;gap:10px;flex-wrap:wrap">'
      + SET_FIELDS[w.w].map(f => '<label style="display:flex;flex-direction:column;gap:4px;font-size:12px;color:var(--muted)">'+f[1]+'<input data-detail="'+w.w+'" data-field="'+f[0]+'" value="'+(d[f[0]]||'')+'" style="min-width:200px" /></label>').join('')
      + '</div></div>';
  });
  html += '</div>';

  html += '<div class="card"><div class="card-h"><span>Order window &amp; caps</span></div><div style="display:flex;gap:14px;flex-wrap:wrap">'
    + '<label style="font-size:12px;color:var(--muted)">Payment window (min)<input id="setWindow" type="number" value="'+(s.windowMin||60)+'" style="width:100px" /></label>'
    + '<label style="font-size:12px;color:var(--muted)">Extend window (min)<input id="setExtend" type="number" value="'+(s.extendMin||30)+'" style="width:100px" /></label>'
    + '<label style="font-size:12px;color:var(--muted)">Claimed hold (hours)<input id="setHold" type="number" value="'+(s.claimedHoldHours||72)+'" style="width:100px" /></label>'
    + SET_WAYS.map(w => '<label style="font-size:12px;color:var(--muted)">Daily cap '+w.w.toUpperCase()+'<input data-cap="'+w.w+'" type="number" value="'+((s.dailyCapOrders||{})[w.w]||0)+'" style="width:100px" /></label>').join('')
    + '</div></div>';
  view.innerHTML = html;
}

async function saveSettings(){
  if(!settingsRaw){ return; }
  const next = JSON.parse(JSON.stringify(settingsRaw));
  next.prices = next.prices || {};
  next.waysOn = next.waysOn || {};
  next.details = next.details || {};
  next.dailyCapOrders = next.dailyCapOrders || {};
  let bad = '';
  document.querySelectorAll('#view-settings input[data-kind="price"]').forEach(inp => {
    const plan = inp.dataset.plan, key = inp.dataset.key, scale = Number(inp.dataset.scale);
    const v = setMinor(inp.value, scale);
    if(v < 0){ bad = bad || (plan + ' ' + key); return; }
    next.prices[plan] = next.prices[plan] || {};
    if(v > 0){ next.prices[plan][key] = v; } else { delete next.prices[plan][key]; }
  });
  if(bad){ alert('Not a valid price: ' + bad); return; }
  document.querySelectorAll('#view-settings input[data-way]').forEach(inp => { next.waysOn[inp.dataset.way] = inp.checked; });
  document.querySelectorAll('#view-settings input[data-detail]').forEach(inp => {
    const way = inp.dataset.detail, f = inp.dataset.field;
    next.details[way] = next.details[way] || {};
    const val = inp.value.trim();
    if(val){ next.details[way][f] = val; } else { delete next.details[way][f]; }
  });
  document.querySelectorAll('#view-settings input[data-cap]').forEach(inp => {
    next.dailyCapOrders[inp.dataset.cap] = Number(inp.value) || 0;
  });
  const w = Number(document.getElementById('setWindow').value);
  const e = Number(document.getElementById('setExtend').value);
  const h = Number(document.getElementById('setHold').value);
  if(w > 0) next.windowMin = w;
  if(e >= 0) next.extendMin = e;
  if(h > 0) next.claimedHoldHours = h;
  const r = await api('/admin/settings', {method:'PUT', body: JSON.stringify(next)});
  if(!r.ok){ const err = await r.json().catch(() => ({})); alert(err.message || err.error || 'Save failed'); return; }
  settingsRaw = await r.json();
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
