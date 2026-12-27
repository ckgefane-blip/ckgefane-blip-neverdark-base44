package main

import (
	"net/http"
	"sort"
)

type publicPlanInfo struct {
	Code       string            `json:"code"`
	Days       int               `json:"days"`
	USD        int64             `json:"usd"`
	Prices     map[string]int64  `json:"prices"`
	ShowDec    map[string]int    `json:"showDec"`
	Currencies map[string]string `json:"currencies"`
}

type publicNodeInfo struct {
	CountryCode string `json:"countryCode"`
	CountryName string `json:"countryName"`
	City        string `json:"city"`
	Status      string `json:"status"`
	LatencyMs   int    `json:"latencyMs"`
}

func (s *Server) handlePublicCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	waysOn := map[string]bool{"usdt": true, "sbp": false, "ngn": false}
	var st PaySettings
	if s.paySvc != nil {
		st = s.paySvc.Settings()
		waysOn = st.WaysOn
	}

	planOrder := []string{"1m", "3m", "12m"}
	plans := make([]publicPlanInfo, 0, len(planOrder))
	for _, code := range planOrder {
		prices := map[string]int64{}
		showDec := map[string]int{}
		currencies := map[string]string{}
		for way, cfg := range payWays {
			showDec[way] = cfg.ShowDec
			currencies[way] = cfg.Currency
			if st.Prices != nil && st.Prices[code] != nil && st.Prices[code][way] > 0 {
				prices[way] = st.Prices[code][way]
			}
		}
		if prices["usdt"] == 0 {
			prices["usdt"] = payPlanUSD[code] * 1000000
		}
		plans = append(plans, publicPlanInfo{
			Code:       code,
			Days:       payPlanDays[code],
			USD:        payPlanUSD[code],
			Prices:     prices,
			ShowDec:    showDec,
			Currencies: currencies,
		})
	}

	rawNodes := s.store.ListNodes()
	nodes := make([]publicNodeInfo, 0, len(rawNodes))
	countrySet := map[string]bool{}
	for _, n := range rawNodes {
		cc := n.CountryCode
		if cc == "" {
			cc = "UN"
		}
		countrySet[cc] = true
		stNode := n.Status
		if stNode == "" {
			stNode = "Working"
		}
		nodes = append(nodes, publicNodeInfo{
			CountryCode: cc,
			CountryName: n.CountryName,
			City:        n.City,
			Status:      stNode,
			LatencyMs:   n.LatencyMs,
		})
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].CountryCode < nodes[j].CountryCode
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"brand":     "NEVERDARK",
		"version":   androidAPKVersion,
		"waysOn":    waysOn,
		"plans":     plans,
		"pricing":   s.pricingCatalogue(),
		"nodes":     nodes,
		"nodeCount": len(nodes),
		"countries": len(countrySet),
		"downloads": map[string]any{
			"androidApk": androidAPKURL,
			"androidVer": androidAPKLabel,
			"iosStatus":  "coming_soon",
			"winStatus":  "coming_soon",
		},
	})
}

func (s *Server) handleLandingPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(landingPageHTML))
}

const landingPageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<meta name="viewport" content="width=device-width,initial-scale=1"/>
<title>NEVERDARK VPN — True Privacy. Unlimited Freedom.</title>
<meta name="description" content="NEVERDARK VPN: Military-grade VLESS + REALITY encryption, Ghost Split for native apps, and instant global privacy."/>
<link rel="preconnect" href="https://fonts.googleapis.com"/>
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin/>
<link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600;700;800&display=swap" rel="stylesheet"/>
<style>
:root{
  --bg:#060608;
  --bg2:#0C0B0E;
  --card:rgba(19,17,15,.88);
  --card-solid:#12100E;
  --border:rgba(79,216,235,.20);
  --border-strong:rgba(79,216,235,.62);
  --gold:#4FD8EB;
  --gold-hi:#A8F1F8;
  --gold-lo:#258DA1;
  --text:#F6F3EC;
  --muted:#A79E8E;
  --muted2:#6E675C;
  --ok:#36D37E;
  --err:#F26464;
}
*{box-sizing:border-box;margin:0;padding:0}
html{scroll-behavior:smooth}
body{
  font-family:'Inter',system-ui,-apple-system,sans-serif;
  background:var(--bg);
  color:var(--text);
  overflow-x:hidden;
  line-height:1.55;
}
a{color:inherit;text-decoration:none}
button,input,select{font:inherit;color:inherit}

.bg-glow{
  position:fixed;inset:0;pointer-events:none;z-index:-1;
  background:
    radial-gradient(900px 540px at 72% 14%, rgba(79,216,235,.16), transparent 60%),
    radial-gradient(700px 440px at 18% 36%, rgba(180,125,38,.09), transparent 62%),
    radial-gradient(900px 500px at 50% 82%, rgba(79,216,235,.07), transparent 65%),
    linear-gradient(180deg, #060608 0%, #09080A 55%, #060608 100%);
}
.container{max-width:1200px;margin:0 auto;padding:0 24px}

.nav{
  position:sticky;top:0;z-index:50;
  backdrop-filter:blur(16px);
  background:rgba(6,6,8,.82);
  border-bottom:1px solid rgba(79,216,235,.14);
}
.nav-inner{
  display:flex;align-items:center;justify-content:space-between;
  height:72px;gap:16px;
}
.brand{display:flex;align-items:center;gap:11px;font-weight:800;letter-spacing:.08em;font-size:17px}
.brand-mark{display:block;width:38px;height:38px;flex:none}
.brand-mark svg{display:block;width:100%;height:100%}
.brand-mark-small{width:30px;height:30px}
.nav-links{display:flex;align-items:center;gap:24px;color:var(--muted);font-size:14px;font-weight:500}
.nav-links a:hover{color:var(--gold-hi)}
.nav-actions{display:flex;align-items:center;gap:10px;position:relative}

.lang-wrap{position:relative}
.lang-btn{
  background:rgba(255,255,255,.04);
  border:1px solid var(--border);
  border-radius:999px;padding:7px 13px;font-size:13px;cursor:pointer;
  display:flex;align-items:center;gap:6px;color:var(--text);
}
.lang-btn:hover{border-color:var(--gold)}
.lang-menu{
  position:absolute;right:0;top:44px;min-width:170px;
  background:#14120F;border:1px solid var(--border-strong);border-radius:12px;
  padding:6px;box-shadow:0 16px 40px rgba(0,0,0,.85);display:none;z-index:80;
}
.lang-menu.open{display:block}
.lang-opt{
  width:100%;text-align:left;background:none;border:none;padding:9px 12px;
  border-radius:8px;font-size:13px;cursor:pointer;display:flex;justify-content:space-between;
}
.lang-opt:hover,.lang-opt.active{background:rgba(79,216,235,.14);color:var(--gold-hi)}

.btn-gold{
  background:linear-gradient(135deg, var(--gold-hi) 0%, var(--gold) 52%, #C98B2B 100%);
  color:#110D06;font-weight:700;border:none;border-radius:10px;
  padding:11px 20px;cursor:pointer;font-size:14px;
  box-shadow:0 6px 24px rgba(79,216,235,.28);
  transition:transform .16s, box-shadow .16s;
  display:inline-flex;align-items:center;justify-content:center;gap:8px;
}
.btn-gold:hover{transform:translateY(-1px);box-shadow:0 10px 30px rgba(79,216,235,.40)}
.btn-outline{
  background:rgba(255,255,255,.02);
  border:1px solid var(--border);
  color:var(--text);font-weight:600;border-radius:10px;
  padding:11px 20px;cursor:pointer;font-size:14px;
  display:inline-flex;align-items:center;justify-content:center;gap:8px;
  transition:border-color .16s, background .16s;
}
.btn-outline:hover{border-color:var(--gold);background:rgba(79,216,235,.07)}

.hero{padding:52px 0 38px;position:relative}
.hero-grid{display:grid;grid-template-columns:1.08fr .92fr;gap:42px;align-items:center}
.pill{
  display:inline-flex;align-items:center;gap:8px;
  padding:6px 14px;border-radius:999px;
  background:rgba(79,216,235,.10);border:1px solid rgba(79,216,235,.32);
  color:var(--gold-hi);font-size:12.5px;font-weight:600;letter-spacing:.02em;
  margin-bottom:16px;
}
.pill-dot{width:7px;height:7px;border-radius:50%;background:var(--gold-hi);box-shadow:0 0 8px var(--gold-hi)}
h1{font-size:clamp(38px,5.2vw,60px);line-height:1.05;font-weight:800;letter-spacing:-.02em}
.gold-text{
  background:linear-gradient(135deg, var(--gold-hi) 0%, var(--gold) 65%, #BA7D22 100%);
  -webkit-background-clip:text;-webkit-text-fill-color:transparent;
}
.hero-sub{font-size:clamp(20px,2.4vw,27px);font-weight:600;margin-top:8px;color:#ECE7DC}
.hero-desc{color:var(--muted);font-size:15.5px;margin-top:14px;max-width:540px}
.hero-bullets{list-style:none;margin:22px 0 28px;display:grid;gap:11px}
.hero-bullets li{display:flex;align-items:center;gap:12px;font-size:15px;font-weight:500;color:#EAE3D5}
.hero-bullets .ic{
  width:28px;height:28px;border-radius:8px;display:grid;place-items:center;
  background:rgba(79,216,235,.11);border:1px solid rgba(79,216,235,.28);color:var(--gold-hi);
  flex-shrink:0;font-size:14px;
}
.hero-ctas{display:flex;flex-wrap:wrap;gap:14px;align-items:center}
.hero-platforms{margin-top:18px;display:flex;align-items:center;gap:14px;flex-wrap:wrap;color:var(--muted);font-size:13px}
.plat-link{display:inline-flex;align-items:center;gap:6px;color:#DFD7C8;cursor:pointer}
.plat-link:hover{color:var(--gold-hi)}

.showcase{position:relative;display:flex;align-items:center;justify-content:center;min-height:460px}
.globe-aura{
  position:absolute;width:430px;height:430px;border-radius:50%;
  background:radial-gradient(circle, rgba(79,216,235,.22) 0%, rgba(79,216,235,.05) 48%, transparent 72%);
  filter:blur(2px);pointer-events:none;
}
.tablet-mock{
  position:relative;left:46px;top:14px;
  width:340px;height:380px;border-radius:22px;
  background:linear-gradient(160deg, #171411, #0B0A0C);
  border:1.5px solid rgba(79,216,235,.34);
  box-shadow:0 28px 70px rgba(0,0,0,.78), 0 0 40px rgba(79,216,235,.12);
  padding:20px;display:flex;flex-direction:column;justify-content:space-between;
}
.phone-mock{
  position:absolute;left:8px;top:36px;z-index:2;
  width:238px;height:420px;border-radius:30px;
  background:linear-gradient(180deg, #161310 0%, #09080A 100%);
  border:2px solid rgba(79,216,235,.55);
  box-shadow:0 24px 60px rgba(0,0,0,.88), 0 0 32px rgba(79,216,235,.18);
  padding:18px 16px;display:flex;flex-direction:column;justify-content:space-between;
}
.power-btn{
  width:96px;height:96px;border-radius:50%;margin:10px auto 6px;
  display:grid;place-items:center;cursor:pointer;
  background:radial-gradient(circle at 35% 30%, rgba(79,216,235,.22), rgba(14,12,10,.95));
  border:2px solid var(--gold);
  box-shadow:0 0 26px rgba(79,216,235,.28), inset 0 0 18px rgba(79,216,235,.15);
  transition:all .22s;color:var(--gold-hi);font-size:32px;
}
.power-btn.on{
  border-color:var(--ok);color:var(--ok);
  box-shadow:0 0 32px rgba(54,211,126,.35), inset 0 0 22px rgba(54,211,126,.18);
}
.mock-status{text-align:center;font-size:13px;font-weight:700;color:var(--ok)}
.mock-status.off{color:var(--muted)}
.mock-sub{text-align:center;font-size:10.5px;color:var(--muted)}
.mock-select{
  width:100%;background:rgba(255,255,255,.04);
  border:1px solid rgba(79,216,235,.28);border-radius:10px;
  padding:8px 10px;font-size:12.5px;color:var(--text);cursor:pointer;
}
.mock-metrics{display:grid;grid-template-columns:1fr 1fr;gap:8px}
.metric-box{background:rgba(255,255,255,.03);border:1px solid rgba(255,255,255,.07);border-radius:10px;padding:8px;text-align:center}
.metric-box small{display:block;font-size:10px;color:var(--muted)}
.metric-box strong{font-size:13px;color:var(--gold-hi)}

.features-strip{display:grid;grid-template-columns:repeat(5,1fr);gap:14px;margin:24px 0 56px}
.feat-card{
  background:var(--card);border:1px solid var(--border);
  border-radius:14px;padding:22px 16px;text-align:center;
  transition:border-color .18s, transform .18s;
}
.feat-card:hover{border-color:var(--gold);transform:translateY(-3px)}
.feat-icon{
  width:42px;height:42px;margin:0 auto 12px;border-radius:11px;
  display:grid;place-items:center;
  background:rgba(79,216,235,.11);border:1px solid rgba(79,216,235,.28);
  color:var(--gold-hi);font-size:20px;
}
.feat-card h3{font-size:14.5px;font-weight:700;margin-bottom:6px}
.feat-card p{font-size:12.5px;color:var(--muted)}

.sec-head{text-align:center;margin-bottom:32px}
.sec-head h2{font-size:clamp(28px,3.6vw,40px);font-weight:800;margin-top:6px}
.sec-head p{color:var(--muted);font-size:15px;margin-top:8px;max-width:680px;margin-left:auto;margin-right:auto}

/* Security & Advantages Deep Dive */
.adv-section{margin:0 0 68px}
.adv-grid{display:grid;grid-template-columns:repeat(3,1fr);gap:18px}
.adv-card{
  background:var(--card);border:1px solid var(--border);border-radius:16px;
  padding:24px;display:flex;flex-direction:column;gap:10px;
}
.adv-card:hover{border-color:var(--border-strong)}
.adv-tag{
  display:inline-block;align-self:flex-start;
  font-size:11px;font-weight:700;text-transform:uppercase;letter-spacing:.06em;
  color:var(--gold-hi);background:rgba(79,216,235,.12);border:1px solid rgba(79,216,235,.28);
  padding:4px 10px;border-radius:999px;
}
.adv-card h3{font-size:17px;font-weight:700}
.adv-card p{font-size:13.5px;color:var(--muted);line-height:1.6}

.toolbar{display:flex;flex-wrap:wrap;justify-content:center;align-items:center;gap:10px;margin-bottom:26px}
.seg-btn{
  background:rgba(255,255,255,.03);border:1px solid var(--border);
  border-radius:999px;padding:7px 16px;font-size:13px;font-weight:600;
  color:var(--muted);cursor:pointer;transition:all .15s;
}
.seg-btn.active{background:rgba(79,216,235,.18);border-color:var(--gold);color:var(--gold-hi)}

.pricing-grid{display:grid;grid-template-columns:repeat(4,1fr);gap:16px;align-items:stretch}
.plan-card{
  position:relative;background:var(--card);border:1px solid var(--border);
  border-radius:18px;padding:24px 20px;display:flex;flex-direction:column;
  justify-content:space-between;transition:transform .18s,border-color .18s,box-shadow .18s;
}
.plan-card.popular{
  border:1.5px solid var(--border-strong);
  box-shadow:0 0 36px rgba(79,216,235,.16);
  background:linear-gradient(180deg, rgba(36,28,16,.92) 0%, rgba(16,14,12,.94) 100%);
}
.plan-card.picked{border-color:var(--gold);box-shadow:0 0 26px rgba(79,216,235,.22)}
.pop-badge{
  position:absolute;top:-13px;left:50%;transform:translateX(-50%);
  background:linear-gradient(135deg, var(--gold-hi), var(--gold));
  color:#120D05;font-size:11px;font-weight:800;padding:4px 12px;border-radius:999px;
  letter-spacing:.03em;white-space:nowrap;
}
.plan-title{font-size:18px;font-weight:700;color:#EAE3D5}
.plan-devices{font-size:12.5px;font-weight:700;color:var(--gold-hi);margin-top:3px}
.plan-price{margin:14px 0 2px;display:flex;align-items:baseline;gap:6px;flex-wrap:wrap}
.plan-price strong{font-size:30px;font-weight:800;letter-spacing:-.02em}
.plan-price span{color:var(--muted);font-size:12.5px}
.plan-per{font-size:12px;color:var(--muted)}
.plan-save{
  display:inline-block;font-size:11px;font-weight:800;color:var(--ok);
  background:rgba(54,211,126,.12);border:1px solid rgba(54,211,126,.34);
  padding:2px 8px;border-radius:999px;margin-top:8px;
}
.plan-save.empty{visibility:hidden}
.plan-desc{font-size:12.5px;color:var(--muted);margin:12px 0 18px;line-height:1.5;flex:1}
.dev-helper{margin:0 auto 26px;max-width:720px;text-align:center}
.dev-helper .lbl{font-size:13px;color:var(--muted);margin-bottom:10px}
.dev-res{font-size:12.5px;color:var(--gold-hi);margin-top:10px;min-height:18px}
.fine{text-align:center;font-size:12.5px;color:var(--muted2);margin-top:18px}
.assure{display:grid;grid-template-columns:repeat(4,1fr);gap:14px;margin-top:24px}
.assure div{background:rgba(255,255,255,.02);border:1px solid var(--border);border-radius:12px;padding:14px}
.assure b{display:block;font-size:13px;margin-bottom:4px}
.assure span{font-size:12px;color:var(--muted)}

.redeem-bar{
  margin:24px auto 0;max-width:620px;
  background:var(--card);border:1px solid var(--border);border-radius:14px;
  padding:14px 16px;display:flex;gap:10px;flex-wrap:wrap;align-items:center;
}
.redeem-bar input{
  flex:1;min-width:190px;background:rgba(255,255,255,.04);
  border:1px solid rgba(255,255,255,.1);border-radius:9px;padding:10px 12px;
  font-size:13.5px;outline:none;
}
.redeem-bar input:focus{border-color:var(--gold)}

.network-card{margin-top:64px;background:var(--card);border:1px solid var(--border);border-radius:18px;padding:26px}
.nodes-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(190px,1fr));gap:12px;margin-top:16px}
.node-chip{
  background:rgba(255,255,255,.03);border:1px solid rgba(79,216,235,.18);
  border-radius:12px;padding:12px 14px;display:flex;align-items:center;justify-content:space-between;
}

.download-banner{
  margin:64px 0;
  background:radial-gradient(circle at 86% 50%, rgba(79,216,235,.16), transparent 45%), var(--card);
  border:1px solid var(--border);border-radius:20px;padding:34px 32px;
  display:grid;grid-template-columns:1.35fr .65fr;gap:26px;align-items:center;
}
.dl-buttons{display:flex;flex-wrap:wrap;gap:12px;margin-top:20px}
.dl-btn{
  background:rgba(255,255,255,.03);border:1px solid rgba(79,216,235,.32);
  border-radius:12px;padding:12px 18px;display:flex;align-items:center;gap:12px;
  cursor:pointer;transition:all .16s;min-width:185px;text-align:left;
}
.dl-btn:hover{border-color:var(--gold-hi);background:rgba(79,216,235,.10)}
.dl-btn small{display:block;font-size:11px;color:var(--muted)}
.dl-btn strong{display:block;font-size:14px}
.shield-emblem{
  width:150px;height:170px;margin:0 auto;display:grid;place-items:center;
  border-radius:24px;border:2px solid var(--gold);
  background:radial-gradient(circle at 40% 30%, rgba(168,241,248,.26), rgba(14,12,10,.96));
  box-shadow:0 0 42px rgba(79,216,235,.24);
  font-size:66px;font-weight:800;color:var(--gold-hi);
}

.faq-cats{display:flex;flex-wrap:wrap;justify-content:center;gap:8px;margin-bottom:22px}
.faq-list{max-width:880px;margin:0 auto;display:grid;gap:11px}
.faq-item{background:var(--card);border:1px solid var(--border);border-radius:14px;overflow:hidden}
.faq-q{
  width:100%;text-align:left;background:none;border:none;padding:17px 20px;
  font-weight:600;font-size:14.5px;cursor:pointer;display:flex;justify-content:space-between;align-items:center;gap:14px;
}
.faq-a{padding:0 20px 18px;color:var(--muted);font-size:13.8px;display:none;line-height:1.65}
.faq-item.open .faq-a{display:block}

footer{margin-top:68px;border-top:1px solid rgba(79,216,235,.16);padding:28px 0 36px;color:var(--muted);font-size:13px}
.footer-row{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:16px}
.footer-links{display:flex;gap:20px;flex-wrap:wrap}
.footer-links a:hover{color:var(--gold-hi)}

.modal-backdrop{
  position:fixed;inset:0;z-index:100;background:rgba(0,0,0,.76);
  backdrop-filter:blur(8px);display:none;align-items:center;justify-content:center;padding:18px;
}
.modal-backdrop.open{display:flex}
.modal{
  width:100%;max-width:520px;max-height:92vh;overflow-y:auto;
  background:#110F0D;border:1px solid var(--border-strong);border-radius:20px;
  padding:26px;box-shadow:0 24px 80px rgba(0,0,0,.9);
}
.modal-head{display:flex;justify-content:space-between;align-items:center;margin-bottom:16px}
.close-x{background:none;border:none;font-size:22px;cursor:pointer;color:var(--muted)}
.field{margin-bottom:14px}
.field label{display:block;font-size:12px;color:var(--muted);margin-bottom:6px}
.field input,.field select{
  width:100%;background:rgba(255,255,255,.04);border:1px solid rgba(255,255,255,.12);
  border-radius:10px;padding:11px 12px;font-size:13.5px;outline:none;
}
.field input:focus{border-color:var(--gold)}
.box-info{background:rgba(79,216,235,.07);border:1px solid rgba(79,216,235,.28);border-radius:12px;padding:14px;font-size:13px;margin:12px 0}
.mono{font-family:ui-monospace,SFMono-Regular,Consolas,monospace;word-break:break-all}
.toast{
  position:fixed;bottom:22px;right:22px;z-index:200;
  background:#1A1610;border:1px solid var(--gold);color:var(--text);
  padding:12px 18px;border-radius:12px;font-size:13.5px;display:none;
  box-shadow:0 12px 32px rgba(0,0,0,.7);
}

/* Story sections: problem, how it works, Ghost Split, closing CTA */
.story{margin:0 0 68px}
.prob-grid,.steps-grid{display:grid;grid-template-columns:repeat(3,1fr);gap:16px}
.prob-card,.step-card{background:var(--card);border:1px solid var(--border);border-radius:14px;padding:22px}
.prob-tag{font-size:11px;font-weight:800;letter-spacing:.12em;text-transform:uppercase;color:var(--gold)}
.prob-card h3,.step-card h3{font-size:16px;font-weight:700;margin:10px 0 6px}
.prob-card p,.step-card p{font-size:13px;color:var(--muted);line-height:1.6}
.step-num{width:30px;height:30px;border-radius:50%;display:grid;place-items:center;font-weight:800;font-size:13px;background:rgba(79,216,235,.12);border:1px solid rgba(79,216,235,.35);color:var(--gold-hi);margin-bottom:4px}
.ghost-wrap{display:grid;grid-template-columns:1fr 1fr;gap:30px;align-items:center}
.ghost-card{background:var(--card);border:1px solid var(--border);border-radius:20px;padding:20px}
.ghost-card svg{width:100%;height:auto;display:block}
.gs{background:var(--card-solid);border:1px solid var(--border);border-radius:18px;padding:12px 12px 14px}
.gs-tube{fill:none;stroke-width:16;stroke-linecap:round;opacity:.1}
.gs-flow{fill:none;stroke-width:3;stroke-linecap:round;stroke-dasharray:2 10;animation:gsdash 1s linear infinite}
@keyframes gsdash{to{stroke-dashoffset:-24}}
.gs-ring{animation:gsring 2.6s ease-out infinite;transform-origin:210px 215px}
@keyframes gsring{0%{transform:scale(.9);opacity:.9}100%{transform:scale(1.5);opacity:0}}
.gs .gs-off-only{display:none}
.gs.off .gs-on-only{display:none}
.gs.off .gs-off-only{display:inline}
.gs.off .gs-bot-flow,.gs.off .gs-bot-tube{stroke:#F26464}
.gs.off .gs-dot-bot{fill:#F26464}
.gs.off .gs-nb,.gs.off .gs-pill-bot{stroke:#F26464;stroke-opacity:.9}
.gs.off .gs-b-bot{fill:#F26464;fill-opacity:.18}
.gs.off .gs-bank{stroke:#F26464}
.gs.off .gs-ring{animation:none;opacity:0}
.gs-bar{display:flex;align-items:center;gap:12px;flex-wrap:wrap;margin-top:12px;padding-top:12px;border-top:1px solid var(--border)}
.gs-toggle{display:inline-flex;align-items:center;gap:11px;cursor:pointer;background:rgba(79,216,235,.10);border:1px solid rgba(79,216,235,.42);color:var(--text);border-radius:999px;padding:6px 16px 6px 6px;font-size:12.5px;font-weight:700;white-space:nowrap}
.gs-toggle .knob{width:38px;height:24px;border-radius:999px;background:var(--gold);position:relative;transition:background .2s;flex:none}
.gs-toggle .knob::after{content:"";position:absolute;top:3px;right:3px;width:18px;height:18px;border-radius:50%;background:#0A1A1E;transition:all .2s}
.gs-toggle[aria-checked="false"] .knob{background:#3A4448}
.gs-toggle[aria-checked="false"] .knob::after{right:17px;background:#A79E8E}
.gs-toggle b{color:var(--gold-hi)}
.gs-toggle[aria-checked="false"] b{color:#F26464}
.gs-hint{font-size:12.5px;color:var(--muted);flex:1 1 200px}
.lanes{display:grid;gap:10px;margin-top:22px}
.lane{display:flex;align-items:center;gap:12px;background:var(--card);border:1px solid var(--border);border-radius:12px;padding:13px 16px}
.lane b{display:block;font-size:13.5px}
.lane small{display:block;font-size:11.5px;color:var(--muted)}
.lane .tag{margin-left:auto;font-size:10.5px;font-weight:800;letter-spacing:.06em;border-radius:999px;padding:4px 10px;white-space:nowrap}
.tag-p{background:rgba(79,216,235,.14);color:var(--gold-hi);border:1px solid rgba(79,216,235,.4)}
.tag-d{background:rgba(255,255,255,.06);color:var(--text);border:1px solid rgba(255,255,255,.18)}
.final-cta{text-align:center;padding:60px 24px;margin:0 0 24px;border-radius:24px;border:1px solid var(--border);background:radial-gradient(circle at 50% 0%, rgba(79,216,235,.16), transparent 65%), var(--card)}
.final-cta h2{font-size:clamp(28px,4vw,44px);font-weight:800;max-width:720px;margin:0 auto 10px}
.final-cta p{color:var(--muted);font-size:15px}
.final-cta .row{display:flex;gap:14px;justify-content:center;flex-wrap:wrap;margin-top:26px}
@media(max-width:960px){.prob-grid,.steps-grid,.ghost-wrap{grid-template-columns:1fr}}
@media (max-width:960px){
  .hero-grid,.download-banner,.adv-grid{grid-template-columns:1fr}
  .pricing-grid,.assure{grid-template-columns:repeat(2,1fr)}
  .features-strip{grid-template-columns:repeat(2,1fr)}
  .nav-links{display:none}
  .showcase{min-height:420px;transform:scale(.92)}
}
@media (max-width:540px){
  .features-strip,.pricing-grid,.assure{grid-template-columns:1fr}
  .tablet-mock{display:none}
  .phone-mock{position:relative;left:0;top:0}
}
</style>
</head>
<body>
<div class="bg-glow"></div>

<header class="nav">
  <div class="container nav-inner">
    <a href="#" class="brand">
      <span class="brand-mark"><svg xmlns="http://www.w3.org/2000/svg" viewBox="6 2 88 90" aria-hidden="true" focusable="false"><g fill="none" stroke-linecap="round" stroke-linejoin="round" stroke-width="6"><path d="M71 23.2A34 34 0 1 1 29 23.2" stroke="#4FD8EB"/><path d="M38 64V38L62 64V10" stroke="#E8F3F6"/></g></svg></span>
      <span>NEVERDARK.</span>
    </a>
    <nav class="nav-links">
      <a href="#how" data-i18n="nav_how">How it works</a>
      <a href="#security" data-i18n="nav_security">Security</a>
      <a href="#ghost" data-i18n="nav_ghost">Ghost Split</a>
      <a href="#pricing" data-i18n="nav_pricing">Pricing</a>
      <a href="#download" data-i18n="nav_download">Download</a>
      <a href="#faq" data-i18n="nav_faq">FAQ</a>
      <a href="#support" onclick="openSupportModal(event)" data-i18n="nav_support">Support</a>
    </nav>
    <div class="nav-actions">
      <div class="lang-wrap">
        <button class="lang-btn" id="langToggle" onclick="toggleLangMenu(event)">🌐 <span id="langLabel">EN</span> ▾</button>
        <div class="lang-menu" id="langMenu">
          <button class="lang-opt active" data-lang="en" onclick="setLang('en')"><span>English</span><span>EN</span></button>
          <button class="lang-opt" data-lang="ru" onclick="setLang('ru')"><span>Русский</span><span>RU</span></button>
          <button class="lang-opt" data-lang="es" onclick="setLang('es')"><span>Español</span><span>ES</span></button>
          <button class="lang-opt" data-lang="fr" onclick="setLang('fr')"><span>Français</span><span>FR</span></button>
          <button class="lang-opt" data-lang="tr" onclick="setLang('tr')"><span>Türkçe</span><span>TR</span></button>
        </div>
      </div>
      <button class="btn-gold" id="accountHeaderBtn" onclick="openCheckoutModal()">
        <span data-i18n="nav_cta">Get Started →</span>
      </button>
    </div>
  </div>
</header>

<main class="container">
  <!-- HERO -->
  <section class="hero">
    <div class="hero-grid">
      <div>
        <div class="pill"><span class="pill-dot"></span> <span data-i18n="hero_badge">The Next Generation VPN</span></div>
        <h1>NEVERDARK <span class="gold-text">VPN</span></h1>
        <div class="hero-sub" data-i18n="hero_sub">True Privacy. Unlimited Freedom.</div>
        <p class="hero-desc" data-i18n="hero_desc">
          Secure your connection, unlock the internet, and stay anonymous — anywhere, anytime.
        </p>

        <ul class="hero-bullets">
          <li><span class="ic">🛡</span> <span data-i18n="b1">Military-Grade Encryption (VLESS + REALITY)</span></li>
          <li><span class="ic">⚡</span> <span data-i18n="b2">Ultra-Fast Global Servers</span></li>
          <li><span class="ic">👁</span> <span data-i18n="b3">No Logs. Ghost Split Keeps Native Apps Working</span></li>
          <li><span class="ic">∞</span> <span data-i18n="b4">Access Restricted Content Without Speed Caps</span></li>
        </ul>

        <div class="hero-ctas">
          <button class="btn-gold" onclick="openCheckoutModal()">
            <span>⬇</span> <span data-i18n="cta_primary">Subscribe &amp; Download →</span>
          </button>
          <a href="#security" class="btn-outline" data-i18n="cta_secondary">▶ Security &amp; Details</a>
        </div>

        <div class="hero-platforms">
          <span data-i18n="avail_for">Available for:</span>
          <a href="#download" class="plat-link">🤖 Android (APK)</a>
          <span>|</span>
          <a href="#download" class="plat-link">🍎 iOS</a>
          <span>|</span>
          <a href="#download" class="plat-link">🪟 Windows</a>
        </div>
      </div>

      <!-- INTERACTIVE LIVE PREVIEW -->
      <div class="showcase">
        <div class="globe-aura"></div>
        <div class="tablet-mock">
          <div style="display:flex;justify-content:space-between;align-items:center;font-size:12px;color:var(--muted)">
            <span>NEVERDARK LIVE</span>
            <span id="tabletStatusPill" style="color:var(--ok);font-weight:700" data-i18n="mock_connected_pill">● Connected</span>
          </div>
          <div style="text-align:center;margin:10px 0">
            <div style="font-size:12px;color:var(--muted)" data-i18n="mock_route">Active Tunnel Route</div>
            <div id="tabletNodeName" style="font-size:20px;font-weight:800;color:var(--gold-hi);margin-top:4px">Auto · Smart Route</div>
            <div style="font-size:12px;color:var(--muted);margin-top:4px" id="tabletStatsLine">128.4 Mbps ↓ · 64.7 Mbps ↑</div>
          </div>
          <canvas id="sparkCanvas" width="300" height="120" style="width:100%;height:110px"></canvas>
          <div style="display:flex;justify-content:space-between;font-size:11px;color:var(--muted)">
            <span>Ghost Split: <strong style="color:var(--gold-hi)">ON (.ru)</strong></span>
            <span>Protocol: <strong style="color:var(--text)">REALITY TLS 1.3</strong></span>
          </div>
        </div>

        <div class="phone-mock">
          <div style="display:flex;justify-content:space-between;align-items:center;font-size:12px;font-weight:700">
            <span>(N) NEVERDARK.</span>
            <span id="liveNodesBadge" style="font-size:10px;color:var(--gold-hi)">● Live</span>
          </div>
          <div style="text-align:center">
            <button class="power-btn on" id="mockPowerBtn" onclick="toggleMockVpn()" title="Click to test interactive preview">⏻</button>
            <div class="mock-status" id="mockConnLabel" data-i18n="mock_connected">Connected</div>
            <div class="mock-sub" id="mockSubLabel" data-i18n="mock_sub">Secure · Private · Anonymous</div>
          </div>
          <div>
            <select class="mock-select" id="mockCountrySelect" onchange="changeMockCountry()">
              <option value="AUTO">✳ Automatic (Smart)</option>
            </select>
            <div class="mock-metrics" style="margin-top:10px">
              <div class="metric-box"><small data-i18n="mock_down">Download</small><strong id="mockDown">128.4 Mbps</strong></div>
              <div class="metric-box"><small data-i18n="mock_up">Upload</small><strong id="mockUp">64.7 Mbps</strong></div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>

  <!-- PROBLEM -->
  <section id="problem" class="story">
    <div class="sec-head">
      <div class="pill"><span class="pill-dot"></span> <span data-i18n="prob_eyebrow">Sound familiar?</span></div>
      <h2 data-i18n="prob_h2">Most VPNs fail exactly when you need them</h2>
      <p data-i18n="prob_sub">Connections get blocked, slowed down, or break the apps you rely on every day. NEVERDARK is built to avoid all three.</p>
    </div>
    <div class="prob-grid">
      <div class="prob-card">
        <span class="prob-tag" data-i18n="prob_1_tag">PROBLEM 01</span>
        <h3 data-i18n="prob_1_h">They get blocked</h3>
        <p data-i18n="prob_1_p">Traditional VPN protocols have a clear signature, which makes them easy for network filters to spot and cut off.</p>
      </div>
      <div class="prob-card">
        <span class="prob-tag" data-i18n="prob_2_tag">PROBLEM 02</span>
        <h3 data-i18n="prob_2_h">They break your daily apps</h3>
        <p data-i18n="prob_2_p">Banking, delivery and government services often refuse to work through a VPN, so you end up switching it off again and again.</p>
      </div>
      <div class="prob-card">
        <span class="prob-tag" data-i18n="prob_3_tag">PROBLEM 03</span>
        <h3 data-i18n="prob_3_h">They want to know who you are</h3>
        <p data-i18n="prob_3_p">Email, phone number, payment profile. Your privacy tool ends up holding more about you than anyone else.</p>
      </div>
    </div>
  </section>

  <!-- HOW IT WORKS -->
  <section id="how" class="story">
    <div class="sec-head">
      <div class="pill"><span class="pill-dot"></span> <span data-i18n="how_eyebrow">How it works</span></div>
      <h2 data-i18n="how_h2">Connected in under a minute</h2>
      <p data-i18n="how_sub">Three steps. No sign-up form, no password, no waiting for an email.</p>
    </div>
    <div class="steps-grid">
      <div class="step-card">
        <div class="step-num">1</div>
        <h3 data-i18n="step_1_h">Install</h3>
        <p data-i18n="step_1_p">Download the app from this page. No store account needed.</p>
      </div>
      <div class="step-card">
        <div class="step-num">2</div>
        <h3 data-i18n="step_2_h">Get your key</h3>
        <p data-i18n="step_2_p">Create an Account Key inside the app. That key is your whole account.</p>
      </div>
      <div class="step-card">
        <div class="step-num">3</div>
        <h3 data-i18n="step_3_h">Tap connect</h3>
        <p data-i18n="step_3_p">One big button, and you are protected. Leave the location on Automatic and the app picks a live server for you.</p>
      </div>
    </div>
  </section>

  <!-- 5 FEATURE CARDS -->
  <section id="features" class="features-strip">
    <div class="feat-card">
      <div class="feat-icon">🔒</div>
      <h3 data-i18n="f1_t">Bank-Grade Security</h3>
      <p data-i18n="f1_d">Your data stays yours with VLESS + REALITY stealth transport.</p>
    </div>
    <div class="feat-card">
      <div class="feat-icon">🌐</div>
      <h3 data-i18n="f2_t">Global Coverage</h3>
      <p data-i18n="f2_d">Connect seamlessly across high-speed international exit nodes.</p>
    </div>
    <div class="feat-card">
      <div class="feat-icon">⚡</div>
      <h3 data-i18n="f3_t">Blazing Fast</h3>
      <p data-i18n="f3_d">Stream, browse and download without throttling or limits.</p>
    </div>
    <div class="feat-card">
      <div class="feat-icon">📱</div>
      <h3 data-i18n="f4_t">Multi-Platform</h3>
      <p data-i18n="f4_d">Android APK live now, with iOS &amp; Windows support rolling out.</p>
    </div>
    <div class="feat-card">
      <div class="feat-icon">👁</div>
      <h3 data-i18n="f5_t">Zero Logs &amp; Ghost Split</h3>
      <p data-i18n="f5_d">Gosuslugi, banks &amp; native .ru apps bypass the tunnel automatically.</p>
    </div>
  </section>

  <!-- SECURITY & TECHNICAL ADVANTAGES -->
  <section id="security" class="adv-section">
    <div class="sec-head">
      <div class="pill"><span class="pill-dot"></span> <span data-i18n="sec_badge">Security &amp; Engineering Advantages</span></div>
      <h2 data-i18n="sec_title">Built to Stay Undetected &amp; Unblocked</h2>
      <p data-i18n="sec_sub">Why NEVERDARK works reliably where traditional VPN protocols get blocked, throttled, or break local banking apps.</p>
    </div>
    <div class="adv-grid">
      <div class="adv-card">
        <span class="adv-tag" data-i18n="adv1_tag">Stealth Protocol</span>
        <h3 data-i18n="adv1_t">VLESS + REALITY (TLS 1.3)</h3>
        <p data-i18n="adv1_d">Traditional VPNs (OpenVPN, WireGuard, IPsec) leave recognizable packet signatures that DPI firewalls block immediately. NEVERDARK disguises your tunnel as ordinary TLS 1.3 HTTPS traffic to major global services — making it practically indistinguishable from normal web browsing.</p>
      </div>
      <div class="adv-card">
        <span class="adv-tag" data-i18n="adv2_tag">Smart Split Tunneling</span>
        <h3 data-i18n="adv2_t">Ghost Split Native Bypass</h3>
        <p data-i18n="adv2_d">You never have to turn off your VPN to pay bills or open government services. Ghost Split automatically routes Gosuslugi, Sberbank, T-Bank, Alfa-Bank, Ozon, Avito, Wildberries, Yandex, and all .ru / .su / .рф domains directly through your local connection while keeping foreign traffic inside the tunnel.</p>
      </div>
      <div class="adv-card">
        <span class="adv-tag" data-i18n="adv3_tag">Zero Identity</span>
        <h3 data-i18n="adv3_t">Anonymous Account Keys</h3>
        <p data-i18n="adv3_d">No email address, no phone number, and no personal profile required. Your subscription is tied only to a cryptographic NEVERDARK-... Account Key, with zero browsing, DNS, or connection logs stored on our servers.</p>
      </div>
      <div class="adv-card">
        <span class="adv-tag" data-i18n="adv4_tag">Leak Protection</span>
        <h3 data-i18n="adv4_t">Kill Switch &amp; DNS Protection</h3>
        <p data-i18n="adv4_d">Enable Kill Switch in Settings to block unencrypted traffic if your tunnel drops momentarily. All tunneled DNS queries resolve inside the encrypted VPN path so your ISP cannot inspect which foreign sites you visit.</p>
      </div>
      <div class="adv-card">
        <span class="adv-tag" data-i18n="adv5_tag">Resilience</span>
        <h3 data-i18n="adv5_t">Survival Mode &amp; Route Hunter</h3>
        <p data-i18n="adv5_d">Switching between Wi-Fi and 4G/LTE mobile data will not leave you stranded. Route Hunter tests active exit paths and Survival Mode keeps your connection alive under strict mobile carrier filtering.</p>
      </div>
      <div class="adv-card">
        <span class="adv-tag" data-i18n="adv6_tag">Private Billing</span>
        <h3 data-i18n="adv6_t">Direct Crypto, SBP &amp; NGN</h3>
        <p data-i18n="adv6_d">Subscribe directly using USDT (Bybit UID), Russian SBP fast transfer, or NGN bank transfer with unique amount matching — avoiding intrusive third-party ad-tracking payment gateways.</p>
      </div>
    </div>
  </section>

  <!-- GHOST SPLIT -->
  <section id="ghost" class="story">
    <div class="ghost-wrap">
      <div>
        <div class="pill"><span class="pill-dot"></span> <span data-i18n="gs_eyebrow">Ghost Split</span></div>
        <h2 style="margin:12px 0 10px" data-i18n="gs_h2">Two worlds, one tap</h2>
        <p style="color:var(--muted);font-size:14.5px" data-i18n="gs_p">Some apps work best outside a VPN, like banking, government services and delivery. Ghost Split sends them straight through and routes the rest through the tunnel. Set it once and forget it.</p>
        <div style="margin-top:20px">
          <button class="btn-gold" onclick="openCheckoutModal()" data-i18n="cta_primary">Subscribe &amp; Download →</button>
        </div>
      </div>
      <div class="ghost-card">
        <div class="gs" id="gs" dir="ltr">
          <svg viewBox="0 0 560 420" role="img" aria-label="Ghost Split routing diagram">
            <defs><radialGradient id="gsGlow"><stop offset="0" stop-color="#4FD8EB" stop-opacity=".5"/><stop offset="1" stop-color="#4FD8EB" stop-opacity="0"/></radialGradient></defs>
            <path d="M110,215 L170,215" class="gs-tube" stroke="#4FD8EB"/>
            <path d="M250,215 C310,215 320,95 380,95" class="gs-tube" stroke="#4FD8EB"/>
            <path class="gs-tube gs-bot-tube" d="M250,215 C310,215 320,335 380,335" stroke="#F6F3EC"/>
            <path id="gsIn" d="M110,215 L170,215" class="gs-flow" stroke="#4FD8EB"/>
            <path id="gsTop" d="M250,215 C310,215 320,95 380,95" class="gs-flow" stroke="#4FD8EB"/>
            <path id="gsBot" d="M250,215 C310,215 320,335 380,335" class="gs-flow gs-bot-flow" stroke="#F6F3EC"/>
            <g>
              <circle r="5" fill="#4FD8EB"><animateMotion dur="1.2s" repeatCount="indefinite"><mpath href="#gsIn"/></animateMotion></circle>
              <circle r="5" fill="#4FD8EB"><animateMotion dur="1.2s" begin="0.6s" repeatCount="indefinite"><mpath href="#gsIn"/></animateMotion></circle>
              <circle r="6" fill="#4FD8EB"><animateMotion dur="2.2s" repeatCount="indefinite"><mpath href="#gsTop"/></animateMotion></circle>
              <circle r="6" fill="#4FD8EB"><animateMotion dur="2.2s" begin="0.75s" repeatCount="indefinite"><mpath href="#gsTop"/></animateMotion></circle>
              <circle r="6" fill="#4FD8EB"><animateMotion dur="2.2s" begin="1.5s" repeatCount="indefinite"><mpath href="#gsTop"/></animateMotion></circle>
              <circle r="6" class="gs-dot-bot" fill="#F6F3EC"><animateMotion dur="2.2s" begin="0.3s" repeatCount="indefinite"><mpath href="#gsBot"/></animateMotion></circle>
              <circle r="6" class="gs-dot-bot" fill="#F6F3EC"><animateMotion dur="2.2s" begin="1.05s" repeatCount="indefinite"><mpath href="#gsBot"/></animateMotion></circle>
              <circle r="6" class="gs-dot-bot" fill="#F6F3EC"><animateMotion dur="2.2s" begin="1.8s" repeatCount="indefinite"><mpath href="#gsBot"/></animateMotion></circle>
            </g>
            <rect x="30" y="170" width="80" height="90" rx="18" fill="#12100E" stroke="#2A3A3E" stroke-width="2"/>
            <path d="M70,196 v14" stroke="#F6F3EC" stroke-width="4" stroke-linecap="round"/>
            <path d="M60,208a14 14 0 1 0 20 0" stroke="#F6F3EC" stroke-width="4" fill="none" stroke-linecap="round"/>
            <circle cx="70" cy="244" r="3" fill="#4FD8EB"/>
            <text x="70" y="284" text-anchor="middle" font-size="12" fill="#A79E8E">Your phone</text>
            <circle cx="210" cy="215" r="70" fill="url(#gsGlow)"/>
            <circle cx="210" cy="215" r="40" fill="#4FD8EB"/>
            <circle cx="210" cy="215" r="48" fill="none" stroke="#4FD8EB" stroke-opacity=".5" class="gs-ring"/>
            <path d="M210,236 V219 M210,219 L194,198 M210,219 L226,198" fill="none" stroke="#0A1A1E" stroke-width="5" stroke-linecap="round" stroke-linejoin="round"/>
            <text x="210" y="292" text-anchor="middle" font-size="13" font-weight="700" fill="#F6F3EC">Ghost Split</text>
            <rect x="255" y="142" width="120" height="26" rx="13" fill="#12100E" stroke="#4FD8EB" stroke-opacity=".6"/>
            <text x="315" y="159" text-anchor="middle" font-size="11.5" font-weight="600" fill="#4FD8EB">Encrypted tunnel</text>
            <rect class="gs-pill-bot" x="255" y="262" width="120" height="26" rx="13" fill="#12100E" stroke="#8A8378" stroke-opacity=".7"/>
            <text class="gs-on-only" x="315" y="279" text-anchor="middle" font-size="11.5" font-weight="600" fill="#F6F3EC">Direct route</text>
            <text class="gs-off-only" x="315" y="279" text-anchor="middle" font-size="11.5" font-weight="600" fill="#F26464">Forced into VPN</text>
            <rect x="380" y="45" width="170" height="100" rx="18" fill="#12100E" stroke="#4FD8EB" stroke-width="2"/>
            <circle cx="412" cy="78" r="13" fill="none" stroke="#4FD8EB" stroke-width="2.5"/>
            <path d="M399,78h26M412,65c-6,7-6,19,0,26M412,65c6,7 6,19 0,26" fill="none" stroke="#4FD8EB" stroke-width="2"/>
            <text x="436" y="83" font-size="15" font-weight="700" fill="#F6F3EC">Open internet</text>
            <text x="465" y="112" text-anchor="middle" font-size="12" fill="#A79E8E">Social · News · Video</text>
            <rect x="415" y="120" width="100" height="16" rx="8" fill="#4FD8EB" fill-opacity=".16"/>
            <text x="465" y="132" text-anchor="middle" font-size="10" font-weight="700" fill="#A8F1F8">PROTECTED</text>
            <rect class="gs-nb" x="380" y="285" width="170" height="100" rx="18" fill="#12100E" stroke="#8A8378" stroke-width="2"/>
            <rect x="398" y="304" width="26" height="24" rx="4" fill="none" stroke="#F6F3EC" stroke-width="2.5" class="gs-bank"/>
            <path d="M398 312h26M404 317v7M411 317v7M418 317v7" stroke="#F6F3EC" stroke-width="2" class="gs-bank"/>
            <text x="436" y="322" font-size="15" font-weight="700" fill="#F6F3EC">Local services</text>
            <text class="gs-on-only" x="465" y="346" text-anchor="middle" font-size="12" fill="#A79E8E">Banks · Gov · Delivery</text>
            <text class="gs-off-only" x="465" y="346" text-anchor="middle" font-size="12" fill="#F26464">Apps may refuse to work</text>
            <rect class="gs-b-bot" x="415" y="356" width="100" height="16" rx="8" fill="#F6F3EC" fill-opacity=".08"/>
            <text class="gs-on-only" x="465" y="368" text-anchor="middle" font-size="10" font-weight="700" fill="#F6F3EC">WORKS AS NORMAL</text>
            <text class="gs-off-only" x="465" y="368" text-anchor="middle" font-size="10" font-weight="700" fill="#F26464">BLOCKED</text>
          </svg>
          <div class="gs-bar">
            <button type="button" class="gs-toggle" id="gsToggle" role="switch" aria-checked="true" aria-label="Ghost Split">
              <span class="knob"></span><span class="gs-lbl">Ghost Split <b id="gsState">ON</b></span>
            </button>
            <span class="gs-hint" id="gsHint" data-i18n="gs_hint_on">Local apps work as normal. Everything else stays protected.</span>
          </div>
        </div>
      </div>
    </div>
    <div class="lanes">
      <div class="lane"><span style="color:var(--gold)">&#9679;</span><div><b data-i18n="lane_1_h">Social, news, streaming</b><small data-i18n="lane_1_s">Foreign and restricted content</small></div><span class="tag tag-p" data-i18n="tag_protected">Protected</span></div>
      <div class="lane"><span style="color:var(--muted)">&#9679;</span><div><b data-i18n="lane_2_h">Banking and payments</b><small data-i18n="lane_2_s">Local financial apps</small></div><span class="tag tag-d" data-i18n="tag_direct">Direct</span></div>
      <div class="lane"><span style="color:var(--muted)">&#9679;</span><div><b data-i18n="lane_3_h">Government and delivery</b><small data-i18n="lane_3_s">Local services and domains</small></div><span class="tag tag-d" data-i18n="tag_direct">Direct</span></div>
      <div class="lane"><span style="color:var(--gold)">&#9679;</span><div><b data-i18n="lane_4_h">Everything else</b><small data-i18n="lane_4_s">Encrypted and private</small></div><span class="tag tag-p" data-i18n="tag_protected">Protected</span></div>
    </div>
  </section>

  <!-- PRICING -->
  <section id="pricing">
    <div class="sec-head">
      <div class="pill"><span class="pill-dot"></span> <span data-i18n="price_badge">Pricing</span></div>
      <h2 data-i18n="price_title">One key. Pick how many devices.</h2>
      <p data-i18n="price_sub">One-time payment. No auto-renewal, no surprise charges. Activated as soon as your payment is confirmed.</p>
    </div>

    <div class="toolbar" id="currencyBar"></div>
    <div class="toolbar" id="periodBar"></div>

    <div class="dev-helper">
      <div class="lbl" data-i18n="dev_q">How many devices do you need?</div>
      <div class="toolbar" id="devicePicker" style="margin-bottom:0"></div>
      <div class="dev-res" id="deviceResult" aria-live="polite"></div>
    </div>

    <div class="pricing-grid" id="pricingGrid"></div>

    <p class="fine" data-i18n="price_fine">Every plan includes every feature. One-time payment, buy again to renew.</p>

    <div class="assure">
      <div><b data-i18n="as_1_h">Move anywhere</b><span data-i18n="as_1_p">Lost or changed your phone? Restore your plan with your Account Key.</span></div>
      <div><b data-i18n="as_2_h">No identity required</b><span data-i18n="as_2_p">No email or phone number tied to your subscription.</span></div>
      <div><b data-i18n="as_3_h">Instant activation</b><span data-i18n="as_3_p">Your plan turns on as soon as payment is confirmed.</span></div>
      <div><b data-i18n="as_4_h">Pay your way</b><span data-i18n="as_4_p">Crypto, bank transfer and more, depending on your currency.</span></div>
    </div>

    <div class="redeem-bar">
      <span style="font-size:13px;font-weight:600;color:var(--gold-hi)">🎟 <span data-i18n="have_code">Have an Access / Gift Code?</span></span>
      <input id="quickCodeInput" placeholder="NVD-XXXX-XXXX"/>
      <button class="btn-outline" onclick="redeemQuickCode()" data-i18n="redeem_btn">Redeem</button>
    </div>
  </section>

  <!-- LIVE NETWORK STATUS -->
  <section class="network-card">
    <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:12px">
      <div>
        <h3 style="font-size:19px;font-weight:700" data-i18n="net_title">Live Global Server Network</h3>
        <p style="font-size:13px;color:var(--muted)" id="netSummaryText" data-i18n="net_syncing">Syncing live node inventory from NEVERDARK Control Plane...</p>
      </div>
      <button class="btn-outline" onclick="loadCatalog(true)" data-i18n="refresh_nodes">↻ Refresh Nodes</button>
    </div>
    <div class="nodes-grid" id="nodesGrid"></div>
  </section>

  <!-- DOWNLOAD BANNER -->
  <section id="download" class="download-banner">
    <div>
      <div class="pill"><span class="pill-dot"></span> <span data-i18n="dl_badge">Ready to Get Started?</span></div>
      <h2 style="font-size:clamp(26px,3.2vw,36px);font-weight:800" data-i18n="dl_title">Download NEVERDARK VPN Today</h2>
      <p style="color:var(--muted);margin-top:8px;font-size:14.5px" data-i18n="dl_sub">
        Install the app on your device and paste your Account Key (or create one inside the app) to connect in seconds.
      </p>
      <div class="dl-buttons">
        <a id="apkDownloadBtn" href="https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk?v=2.0.0-39" class="dl-btn" download>
          <span style="font-size:26px">🤖</span>
          <div>
            <small id="apkMeta" data-i18n="dl_android_sub">For Android · APK</small>
            <strong data-i18n="dl_android_btn">Download APK</strong>
            <small id="apkVer" style="display:block;opacity:.75">v2.0.0 (build 39)</small>
          </div>
        </a>
        <a class="dl-btn" href="https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-payment-preview-2.0.0-36.apk" download>Payment preview APK (build 36)</a>
        <button class="dl-btn" onclick="toast(tr('toast_ios'))">
          <span style="font-size:26px">🍎</span>
          <div>
            <small data-i18n="dl_ios_sub">For iOS · Coming Soon</small>
            <strong data-i18n="dl_ios_btn">App Store</strong>
          </div>
        </button>
        <button class="dl-btn" onclick="toast(tr('toast_win'))">
          <span style="font-size:26px">🪟</span>
          <div>
            <small data-i18n="dl_win_sub">For Windows · Coming Soon</small>
            <strong data-i18n="dl_win_btn">Windows Client</strong>
          </div>
        </button>
      </div>
    </div>
    <div>
      <div class="shield-emblem">N</div>
    </div>
  </section>

  <!-- COMPREHENSIVE FAQ -->
  <section id="faq">
    <div class="sec-head">
      <div class="pill"><span class="pill-dot"></span> <span data-i18n="faq_badge">Help &amp; Troubleshooting</span></div>
      <h2 data-i18n="faq_title">Frequently Asked Questions</h2>
      <p data-i18n="faq_sub">Everything you need to know about privacy, setup, payments, Ghost Split, and solving common connection issues.</p>
    </div>
    <div class="faq-cats" id="faqCats">
      <button class="seg-btn active" onclick="filterFaq('all',this)" data-i18n="faq_cat_all">All</button>
      <button class="seg-btn" onclick="filterFaq('apps',this)" data-i18n="faq_cat_apps">Apps &amp; Routing</button>
      <button class="seg-btn" onclick="filterFaq('pay',this)" data-i18n="faq_cat_pay">Billing &amp; Keys</button>
      <button class="seg-btn" onclick="filterFaq('tech',this)" data-i18n="faq_cat_tech">Troubleshooting</button>
    </div>
    <div class="faq-list" id="faqList"></div>
  </section>
  <!-- CLOSING CTA -->
  <section class="final-cta">
    <h2 data-i18n="final_h2">Privacy shouldn't be a privilege.</h2>
    <p data-i18n="final_sub">Install, create your key, connect. It takes less than a minute.</p>
    <div class="row">
      <button class="btn-gold" onclick="openCheckoutModal()" data-i18n="cta_primary">Subscribe &amp; Download →</button>
      <a href="https://t.me/neverdark_vpn" class="btn-outline" rel="noopener" data-i18n="cta_tg">Join our Telegram</a>
    </div>
  </section>
</main>

<footer>
  <div class="container footer-row">
    <div class="brand">
      <span class="brand-mark brand-mark-small"><svg xmlns="http://www.w3.org/2000/svg" viewBox="6 2 88 90" aria-hidden="true" focusable="false"><g fill="none" stroke-linecap="round" stroke-linejoin="round" stroke-width="6"><path d="M71 23.2A34 34 0 1 1 29 23.2" stroke="#4FD8EB"/><path d="M38 64V38L62 64V10" stroke="#E8F3F6"/></g></svg></span>
      <span>NEVERDARK.</span>
    </div>
    <div class="footer-links">
      <a href="#how" data-i18n="nav_how">How it works</a>
      <a href="#ghost" data-i18n="nav_ghost">Ghost Split</a>
      <a href="#security" data-i18n="nav_security">Security</a>
      <a href="#pricing" data-i18n="nav_pricing">Pricing</a>
      <a href="#download" data-i18n="nav_download">Download</a>
      <a href="#support" onclick="openSupportModal(event)" data-i18n="nav_support">Support</a>
    </div>
    <div data-i18n="footer_copy">2026 © OTSI LTD. All rights reserved. · Stay Private. Stay Free.</div>
  </div>
</footer>

<!-- SUBSCRIBE / ACCOUNT / PAYMENT MODAL -->
<div class="modal-backdrop" id="checkoutModal">
  <div class="modal">
    <div class="modal-head">
      <h3 style="font-size:19px;font-weight:800" data-i18n="modal_title">NEVERDARK · Account &amp; Subscribe</h3>
      <button class="close-x" onclick="closeModal('checkoutModal')">✕</button>
    </div>

    <div class="box-info" id="acctBox">
      <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">
        <div>
          <small style="color:var(--muted);display:block" data-i18n="modal_your_key">Your Account Key</small>
          <strong id="acctKeyDisplay" class="mono">Not signed in yet</strong>
          <div id="acctStatusDisplay" style="font-size:12px;color:var(--muted);margin-top:3px"></div>
        </div>
        <div style="display:flex;gap:8px">
          <button class="btn-outline" style="padding:7px 12px;font-size:12px" onclick="createInstantAccount()" data-i18n="modal_new_key">+ New Key</button>
          <button class="btn-outline" style="padding:7px 12px;font-size:12px" onclick="copyAcctKey()" data-i18n="modal_copy">Copy</button>
        </div>
      </div>
      <div style="display:flex;gap:8px;margin-top:10px">
        <input id="manualKeyInput" placeholder="NEVERDARK-..." style="flex:1;background:rgba(0,0,0,.35);border:1px solid rgba(255,255,255,.12);border-radius:8px;padding:8px 10px;font-size:12.5px"/>
        <button class="btn-outline" style="padding:7px 12px;font-size:12px" onclick="loadExistingAccount()" data-i18n="modal_signin">Sign In</button>
      </div>
    </div>

    <div id="orderBuilder">
      <div class="field">
        <label data-i18n="modal_plan">Selected Plan</label>
        <select id="modalPlan"></select>
      </div>
      <div class="field">
        <label data-i18n="modal_period">Billing Period</label>
        <select id="modalPeriod"></select>
      </div>
      <div class="field">
        <label data-i18n="modal_way">Payment Method</label>
        <select id="modalWay" onchange="toggleNetworkField()">
          <option value="usdt">USDT · Bybit UID</option>
          <option value="sbp">RUB · SBP</option>
          <option value="ngn">NGN · Bank transfer</option>
        </select>
      </div>
      <div class="field" id="networkField">
        <label data-i18n="modal_net">USDT Network</label>
        <select id="modalNetwork">
          <option value="bybit_uid">Bybit UID transfer (free, instant)</option>
        </select>
      </div>
      <button class="btn-gold" style="width:100%" onclick="createOrder()" data-i18n="modal_gen">Generate Payment Details →</button>
    </div>

    <div id="orderPaymentBox" style="display:none;margin-top:14px">
      <div class="box-info" style="border-color:var(--gold)">
        <div style="display:flex;justify-content:space-between;align-items:center">
          <strong id="ordCode" style="color:var(--gold-hi)">ORDER</strong>
          <span id="ordStatusBadge" style="font-size:12px;font-weight:700;color:var(--gold-hi)">CREATED</span>
        </div>
        <div style="font-size:24px;font-weight:800;margin:8px 0" id="ordAmount">—</div>
        <div style="font-size:12.5px;color:var(--muted)" id="ordDestLabel" data-i18n="modal_send_to">Send exact amount to:</div>
        <div class="mono" id="ordDestValue" style="white-space:pre-line;margin:6px 0;padding:8px;background:rgba(0,0,0,.4);border-radius:8px;font-size:12.5px">—</div>
        <div style="display:flex;gap:8px;margin-top:8px">
          <button class="btn-outline" style="padding:7px 12px;font-size:12px" onclick="copyText(document.getElementById('ordDestValue').textContent)" data-i18n="modal_copy_dest">Copy Details</button>
          <button class="btn-outline" style="padding:7px 12px;font-size:12px" onclick="copyText(document.getElementById('ordAmountRaw').value)" data-i18n="modal_copy_amt">Copy Amount</button>
          <input type="hidden" id="ordAmountRaw"/>
        </div>
      </div>
      <div class="field">
        <label data-i18n="modal_note">Your Bybit UID or bank reference</label>
        <input id="claimNote" placeholder="Your Bybit UID / sender name / last 4 digits"/>
      </div>
      <button class="btn-gold" style="width:100%" onclick="submitOrderClaim()" data-i18n="modal_paid">✓ I've Sent Payment</button>
      <button class="btn-outline" style="width:100%;margin-top:8px" onclick="resetOrderView()" data-i18n="modal_back">← Choose Another Plan / Method</button>
    </div>
  </div>
</div>

<!-- SUPPORT MODAL -->
<div class="modal-backdrop" id="supportModal">
  <div class="modal">
    <div class="modal-head">
      <h3 style="font-size:18px;font-weight:800" data-i18n="sup_title">NEVERDARK Support</h3>
      <button class="close-x" onclick="closeModal('supportModal')">✕</button>
    </div>
    <p style="color:var(--muted);font-size:14px" data-i18n="sup_desc">Need help activating your Account Key, confirming a payment, or installing the APK?</p>
    <div class="box-info">
      <div><strong>Control Plane:</strong> <span class="mono">https://api.otsi.cc</span></div>
      <div style="margin-top:6px"><strong>Telegram Support:</strong> <span class="mono">@neverdark_pay_bot</span></div>
      <div style="margin-top:6px"><strong>Direct APK:</strong> <a href="https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk?v=2.0.0-39" style="color:var(--gold-hi);text-decoration:underline">neverdark-vpn-release.apk</a></div>
    </div>
  </div>
</div>

<div class="toast" id="toast"></div>

<script>
const API = '';
let catalog = null;
let pricing = null;
let selectedCurrency = 'RUB';
let selectedPeriod = '1m';
let selectedDevices = 0;
let currentLang = 'en';
let faqFilter = 'all';
let mockOn = true;
let activeOrderId = null;
let pollTimer = null;

const I18N = {
  en: {
    nav_features:'Features', nav_security:'Security', nav_pricing:'Pricing', nav_download:'Download', nav_faq:'FAQ', nav_support:'Support',
    nav_cta:'Get Started →', hero_badge:'The Next Generation VPN', hero_sub:'True Privacy. Unlimited Freedom.',
    hero_desc:'Secure your connection, unlock the internet, and stay anonymous — anywhere, anytime.',
    b1:'Military-Grade Encryption (VLESS + REALITY)', b2:'Ultra-Fast Global Servers',
    b3:'No Logs. Ghost Split Keeps Native Apps Working', b4:'Access Restricted Content Without Speed Caps',
    cta_primary:'Subscribe & Download →', cta_secondary:'▶ Security & Details', avail_for:'Available for:',
    mock_connected_pill:'● Connected', mock_disconnected_pill:'○ Disconnected', mock_route:'Active Tunnel Route',
    mock_connected:'Connected', mock_disconnected:'Disconnected', mock_sub:'Secure · Private · Anonymous', mock_sub_off:'Tap power to simulate',
    mock_down:'Download', mock_up:'Upload',
    f1_t:'Bank-Grade Security', f1_d:'Your data stays yours with VLESS + REALITY stealth transport.',
    f2_t:'Global Coverage', f2_d:'Connect seamlessly across high-speed international exit nodes.',
    f3_t:'Blazing Fast', f3_d:'Stream, browse and download without throttling or limits.',
    f4_t:'Multi-Platform', f4_d:'Android APK live now, with iOS & Windows support rolling out.',
    f5_t:'Zero Logs & Ghost Split', f5_d:'Gosuslugi, banks & native .ru apps bypass the tunnel automatically.',
    sec_badge:'Security & Engineering Advantages', sec_title:'Built to Stay Undetected & Unblocked',
    sec_sub:'Why NEVERDARK works reliably where traditional VPN protocols get blocked, throttled, or break local banking apps.',
    adv1_tag:'Stealth Protocol', adv1_t:'VLESS + REALITY (TLS 1.3)',
    adv1_d:'Traditional VPNs (OpenVPN, WireGuard, IPsec) leave recognizable packet signatures that DPI firewalls block immediately. NEVERDARK disguises your tunnel as ordinary TLS 1.3 HTTPS traffic to major global services — making it practically indistinguishable from normal web browsing.',
    adv2_tag:'Smart Split Tunneling', adv2_t:'Ghost Split Native Bypass',
    adv2_d:'You never have to turn off your VPN to pay bills or open government services. Ghost Split automatically routes Gosuslugi, Sberbank, T-Bank, Alfa-Bank, Ozon, Avito, Wildberries, Yandex, and all .ru / .su / .рф domains directly through your local connection while keeping foreign traffic inside the tunnel.',
    adv3_tag:'Zero Identity', adv3_t:'Anonymous Account Keys',
    adv3_d:'No email address, no phone number, and no personal profile required. Your subscription is tied only to a cryptographic NEVERDARK-... Account Key, with zero browsing, DNS, or connection logs stored on our servers.',
    adv4_tag:'Leak Protection', adv4_t:'Kill Switch & DNS Protection',
    adv4_d:'Enable Kill Switch in Settings to block unencrypted traffic if your tunnel drops momentarily. All tunneled DNS queries resolve inside the encrypted VPN path so your ISP cannot inspect which foreign sites you visit.',
    adv5_tag:'Resilience', adv5_t:'Survival Mode & Route Hunter',
    adv5_d:'Switching between Wi-Fi and 4G/LTE mobile data will not leave you stranded. Route Hunter tests active exit paths and Survival Mode keeps your connection alive under strict mobile carrier filtering.',
    adv6_tag:'Private Billing', adv6_t:'Direct Crypto, SBP & NGN',
    adv6_d:'Subscribe directly using USDT (Bybit UID), Russian SBP fast transfer, or NGN bank transfer with unique amount matching — avoiding intrusive third-party ad-tracking payment gateways.',
    price_badge:'Pricing', price_title:'One key. Pick how many devices.',
    price_sub:'One-time payment. No auto-renewal, no surprise charges. Activated as soon as your payment is confirmed.',
    per_1m:'1 month', per_6m:'6 months', per_12m:'12 months', per_month:'/ month',
    dev_q:'How many devices do you need?', dev_suggest:'{plan} covers {n} devices.', dev_suggest_max:'Max covers 10 devices. Need more? Contact us.',
    device_sg:'device', device_pl:'devices', per_device:'per device', save:'Save {pct}% per device',
    choose_solo:'Choose Solo', choose_plus:'Choose Plus', choose_family:'Choose Family', choose_max:'Choose Max',
    best_value:'Best value for most', coming_soon:'Coming Soon',
    plan_solo_d:'Perfect for personal use.', plan_plus_d:'Ideal for power users and small teams.',
    plan_family_d:'Cover the whole household. Not sure? Most people choose Family.',
    plan_max_d:'Lowest price per device, for large households or teams.',
    price_fine:'Every plan includes every feature. One-time payment, buy again to renew.',
    as_1_h:'Move anywhere', as_1_p:'Lost or changed your phone? Restore your plan with your Account Key.',
    as_2_h:'No identity required', as_2_p:'No email or phone number tied to your subscription.',
    as_3_h:'Instant activation', as_3_p:'Your plan turns on as soon as payment is confirmed.',
    as_4_h:'Pay your way', as_4_p:'Crypto, bank transfer and more, depending on your currency.',
    have_code:'Have an Access / Gift Code?', redeem_btn:'Redeem',
    net_title:'Live Global Server Network', net_syncing:'Syncing live node inventory from NEVERDARK Control Plane...', refresh_nodes:'↻ Refresh Nodes',
    dl_badge:'Ready to Get Started?', dl_title:'Download NEVERDARK VPN Today',
    dl_sub:'Install the app on your device and paste your Account Key (or create one inside the app) to connect in seconds.',
    dl_android_sub:'For Android · APK', dl_android_btn:'Download APK', dl_ios_sub:'For iOS · Coming Soon', dl_ios_btn:'App Store', dl_win_sub:'For Windows · Coming Soon', dl_win_btn:'Windows Client',
    faq_badge:'Help & Troubleshooting', faq_title:'Frequently Asked Questions',
    faq_sub:'Everything you need to know about privacy, setup, payments, Ghost Split, and solving common connection issues.',
    faq_cat_all:'All', faq_cat_apps:'Apps & Routing', faq_cat_pay:'Billing & Keys', faq_cat_tech:'Troubleshooting',
    footer_copy:'2026 © OTSI LTD. All rights reserved. · Stay Private. Stay Free.',
    modal_title:'NEVERDARK · Account & Subscribe', modal_your_key:'Your Account Key', modal_not_signed:'Not signed in yet',
    modal_new_key:'+ New Key', modal_copy:'Copy', modal_signin:'Sign In', modal_plan:'Selected Plan', modal_period:'Billing Period', modal_way:'Payment Method',
    modal_net:'USDT Network', modal_gen:'Generate Payment Details →', modal_send_to:'Send exact amount to:',
    modal_copy_dest:'Copy Details', modal_copy_amt:'Copy Amount', modal_note:'Your Bybit UID or bank reference',
    modal_paid:"✓ I've Sent Payment", modal_back:'← Choose Another Plan / Method',
    sup_title:'NEVERDARK Support', sup_desc:'Need help activating your Account Key, confirming a payment, or installing the APK?',
    toast_ios:'iOS build is in TestFlight review — use your Account Key once released.',
    toast_win:'Windows desktop client coming soon — Android APK is live now!',
    nav_how:'How it works', nav_ghost:'Ghost Split', cta_tg:'Join our Telegram',
    prob_eyebrow:'Sound familiar?', prob_h2:'Most VPNs fail exactly when you need them',
    prob_sub:'Connections get blocked, slowed down, or break the apps you rely on every day. NEVERDARK is built to avoid all three.',
    prob_1_tag:'PROBLEM 01', prob_1_h:'They get blocked', prob_1_p:'Traditional VPN protocols have a clear signature, which makes them easy for network filters to spot and cut off.',
    prob_2_tag:'PROBLEM 02', prob_2_h:'They break your daily apps', prob_2_p:'Banking, delivery and government services often refuse to work through a VPN, so you end up switching it off again and again.',
    prob_3_tag:'PROBLEM 03', prob_3_h:'They want to know who you are', prob_3_p:'Email, phone number, payment profile. Your privacy tool ends up holding more about you than anyone else.',
    how_eyebrow:'How it works', how_h2:'Connected in under a minute', how_sub:'Three steps. No sign-up form, no password, no waiting for an email.',
    step_1_h:'Install', step_1_p:'Download the app from this page. No store account needed.',
    step_2_h:'Get your key', step_2_p:'Create an Account Key inside the app. That key is your whole account.',
    step_3_h:'Tap connect', step_3_p:'One big button, and you are protected. Leave the location on Automatic and the app picks a live server for you.',
    gs_eyebrow:'Ghost Split', gs_h2:'Two worlds, one tap',
    gs_p:'Some apps work best outside a VPN, like banking, government services and delivery. Ghost Split sends them straight through and routes the rest through the tunnel. Set it once and forget it.',
    gs_on:'Ghost Split ON', gs_hint_on:'Local apps work as normal. Everything else stays protected.',
    gs_hint_off:'Without Ghost Split, local apps often refuse VPN traffic, so you end up switching the VPN off.',
    lane_1_h:'Social, news, streaming', lane_1_s:'Foreign and restricted content',
    lane_2_h:'Banking and payments', lane_2_s:'Local financial apps',
    lane_3_h:'Government and delivery', lane_3_s:'Local services and domains',
    lane_4_h:'Everything else', lane_4_s:'Encrypted and private',
    tag_protected:'Protected', tag_direct:'Direct',
    final_h2:"Privacy shouldn't be a privilege.", final_sub:'Install, create your key, connect. It takes less than a minute.'
  },
  ru: {
    nav_features:'Функции', nav_security:'Защита', nav_pricing:'Тарифы', nav_download:'Скачать', nav_faq:'FAQ', nav_support:'Поддержка',
    nav_cta:'Начать →', hero_badge:'VPN Нового Поколения', hero_sub:'Настоящая приватность. Полная свобода.',
    hero_desc:'Защитите соединение, откройте доступ ко всему интернету и оставайтесь анонимными — где угодно и когда угодно.',
    b1:'Шифрование военного уровня (VLESS + REALITY)', b2:'Сверхбыстрые серверы по всему миру',
    b3:'Без логов. Ghost Split сохраняет работу Госуслуг и банков', b4:'Доступ к заблокированным ресурсам без ограничений скорости',
    cta_primary:'Подписаться и скачать →', cta_secondary:'▶ Защита и детали', avail_for:'Доступно для:',
    mock_connected_pill:'● Подключено', mock_disconnected_pill:'○ Отключено', mock_route:'Активный маршрут',
    mock_connected:'Подключено', mock_disconnected:'Отключено', mock_sub:'Защита · Приватность · Анонимность', mock_sub_off:'Нажмите для проверки',
    mock_down:'Загрузка', mock_up:'Отдача',
    f1_t:'Банковская защита', f1_d:'Ваши данные остаются только вашими благодаря стелс-транспорту VLESS + REALITY.',
    f2_t:'Глобальная сеть', f2_d:'Стабильное подключение к быстрым зарубежным серверам.',
    f3_t:'Молниеносная скорость', f3_d:'Смотрите видео и скачивайте файлы без урезания скорости.',
    f4_t:'Мультиплатформа', f4_d:'Android APK уже доступен, iOS и Windows на подходе.',
    f5_t:'Без логов и Ghost Split', f5_d:'Госуслуги, банки и все .ru-приложения работают напрямую автоматически.',
    sec_badge:'Технологии и безопасность', sec_title:'Создан, чтобы не блокироваться',
    sec_sub:'Почему NEVERDARK стабильно работает там, где обычные VPN блокируются или ломают российские банки.',
    adv1_tag:'Стелс-протокол', adv1_t:'VLESS + REALITY (TLS 1.3)',
    adv1_d:'Классические VPN (OpenVPN, WireGuard, IPsec) легко распознаются и блокируются DPI-фильтрами. NEVERDARK маскирует трафик под обычное защищённое HTTPS-соединение TLS 1.3 — провайдер видит стандартный веб-трафик.',
    adv2_tag:'Умное разделение', adv2_t:'Ghost Split для локальных приложений',
    adv2_d:'Вам больше не нужно выключать VPN для оплаты или госсервисов. Ghost Split автоматически направляет Госуслуги, Сбербанк, Т-Банк, Альфа-Банк, Ozon, Avito, Wildberries, Яндекс и все домены .ru / .su / .рф напрямую, а зарубежные сайты — через VPN.',
    adv3_tag:'Анонимность', adv3_t:'Ключи доступа без регистрации',
    adv3_d:'Никакого email, номера телефона или паспорта. Подписка привязана только к криптографическому ключу NEVERDARK-... — мы не храним историю посещений, DNS-запросы или логи подключений.',
    adv4_tag:'Защита от утечек', adv4_t:'Kill Switch и защита DNS',
    adv4_d:'Включите Kill Switch в настройках, чтобы заблокировать незашифрованный трафик при обрыве связи. Все DNS-запросы для зарубежных сайтов проходят внутри зашифрованного туннеля.',
    adv5_tag:'Отказоустойчивость', adv5_t:'Survival Mode и Route Hunter',
    adv5_d:'Переключение между Wi-Fi и 4G/LTE не разорвёт защиту. Route Hunter проверяет доступность узлов, а Survival Mode удерживает соединение даже при жёстких ограничениях мобильных операторов.',
    adv6_tag:'Удобная оплата', adv6_t:'USDT, СБП и банковские переводы',
    adv6_d:'Оплачивайте напрямую через USDT (Bybit UID), СБП (по копейкам для точной сверки) или перевод NGN без сторонних рекламных трекеров.',
    price_badge:'Тарифы', price_title:'Один ключ. Выберите число устройств.',
    price_sub:'Разовый платёж. Без автосписаний и скрытых комиссий. Активация сразу после подтверждения оплаты.',
    per_1m:'1 месяц', per_6m:'6 месяцев', per_12m:'12 месяцев', per_month:'/ мес.',
    dev_q:'Сколько устройств вам нужно?', dev_suggest:'Тариф {plan} покрывает {n} устр.', dev_suggest_max:'Max покрывает 10 устройств. Нужно больше? Напишите нам.',
    device_sg:'устройство', device_pl:'устройств', per_device:'за устройство', save:'Экономия {pct}% на устройство',
    choose_solo:'Выбрать Solo', choose_plus:'Выбрать Plus', choose_family:'Выбрать Family', choose_max:'Выбрать Max',
    best_value:'Лучший выбор', coming_soon:'Скоро',
    plan_solo_d:'Для личного использования.', plan_plus_d:'Для активных пользователей и небольших команд.',
    plan_family_d:'Для всей семьи. Сомневаетесь? Большинство выбирают Family.',
    plan_max_d:'Самая низкая цена за устройство — для больших семей и команд.',
    price_fine:'Во всех тарифах все функции. Разовый платёж, продление — новой покупкой.',
    as_1_h:'Переезд без потерь', as_1_p:'Потеряли телефон? Верните тариф по ключу аккаунта.',
    as_2_h:'Без личности', as_2_p:'К подписке не привязаны e-mail или номер телефона.',
    as_3_h:'Мгновенная активация', as_3_p:'Тариф включается сразу после подтверждения оплаты.',
    as_4_h:'Оплата как удобно', as_4_p:'Криптовалюта, банковский перевод и другое — в зависимости от валюты.',
    have_code:'Есть промокод или ключ доступа?', redeem_btn:'Активировать',
    net_title:'Серверы онлайн', net_syncing:'Синхронизация списка активных серверов...', refresh_nodes:'↻ Обновить серверы',
    dl_badge:'Готовы начать?', dl_title:'Скачайте NEVERDARK VPN сегодня',
    dl_sub:'Установите приложение и вставьте свой ключ аккаунта (или создайте новый прямо здесь).',
    dl_android_sub:'Для Android · APK', dl_android_btn:'Скачать APK', dl_ios_sub:'Для iOS · Скоро', dl_ios_btn:'App Store', dl_win_sub:'Для Windows · Скоро', dl_win_btn:'Клиент Windows',
    faq_badge:'Помощь и решение проблем', faq_title:'Частые вопросы (FAQ)',
    faq_sub:'Всё о приватности, установке, оплате, работе Ghost Split и решении любых возможных проблем.',
    faq_cat_all:'Все', faq_cat_apps:'Приложения и маршруты', faq_cat_pay:'Оплата и ключи', faq_cat_tech:'Решение проблем',
    footer_copy:'2026 © OTSI LTD. Все права защищены. · Оставайтесь свободными.',
    modal_title:'NEVERDARK · Аккаунт и оплата', modal_your_key:'Ваш ключ аккаунта', modal_not_signed:'Вход не выполнен',
    modal_new_key:'+ Новый ключ', modal_copy:'Копировать', modal_signin:'Войти', modal_plan:'Выбранный тариф', modal_period:'Период оплаты', modal_way:'Способ оплаты',
    modal_net:'Сеть USDT', modal_gen:'Получить реквизиты →', modal_send_to:'Переведите точную сумму:',
    modal_copy_dest:'Копировать реквизиты', modal_copy_amt:'Копировать сумму', modal_note:'Ваш UID Bybit или комментарий к переводу',
    modal_paid:'✓ Я оплатил(а)', modal_back:'← Выбрать другой тариф / способ',
    sup_title:'Поддержка NEVERDARK', sup_desc:'Нужна помощь с активацией ключа, подтверждением оплаты или установкой APK?',
    toast_ios:'Версия для iOS проходит проверку TestFlight — ваш ключ подойдёт после релиза.',
    toast_win:'Клиент для Windows скоро выйдет — сейчас доступен Android APK!',
    nav_how:'Как это работает', nav_ghost:'Ghost Split', cta_tg:'Наш Telegram',
    prob_eyebrow:'Знакомо?', prob_h2:'Обычные VPN подводят в самый нужный момент',
    prob_sub:'Соединения блокируются, замедляются или ломают нужные каждый день приложения. NEVERDARK создан, чтобы избежать всех трёх проблем.',
    prob_1_tag:'ПРОБЛЕМА 01', prob_1_h:'Их блокируют', prob_1_p:'У классических VPN-протоколов заметная сигнатура, поэтому сетевые фильтры легко их распознают и обрывают.',
    prob_2_tag:'ПРОБЛЕМА 02', prob_2_h:'Они ломают локальные приложения', prob_2_p:'Банки, доставка и госуслуги часто не работают через VPN, и вам приходится постоянно его выключать.',
    prob_3_tag:'ПРОБЛЕМА 03', prob_3_h:'Они собирают ваши данные', prob_3_p:'Почта, телефон, платёжный профиль. В итоге сервис приватности знает о вас больше остальных.',
    how_eyebrow:'Как это работает', how_h2:'Подключение меньше чем за минуту', how_sub:'Три шага. Без анкет, паролей и ожидания писем.',
    step_1_h:'Установите', step_1_p:'Скачайте приложение прямо с этой страницы. Магазины приложений не нужны.',
    step_2_h:'Получите ключ', step_2_p:'Создайте Account Key внутри приложения. Этот ключ и есть ваш аккаунт.',
    step_3_h:'Нажмите «Подключить»', step_3_p:'Одна кнопка — и вы под защитой. Оставьте локацию «Автоматически», чтобы приложение само выбрало быстрый сервер.',
    gs_eyebrow:'Ghost Split', gs_h2:'Два мира в одном касании',
    gs_p:'Банки, госуслуги и доставка лучше работают без VPN. Ghost Split направляет их напрямую, а всё остальное — через защищённый туннель.',
    gs_on:'Ghost Split ВКЛ', gs_hint_on:'Локальные приложения работают как обычно. Остальное защищено.',
    gs_hint_off:'Без Ghost Split локальные сервисы часто не открываются через VPN, и его приходится отключать.',
    lane_1_h:'Соцсети, новости, видео', lane_1_s:'Зарубежные и ограниченные ресурсы',
    lane_2_h:'Банки и платежи', lane_2_s:'Локальные финансовые приложения',
    lane_3_h:'Госуслуги и доставка', lane_3_s:'Местные сервисы и домены',
    lane_4_h:'Всё остальное', lane_4_s:'Зашифровано и приватно',
    tag_protected:'Защищено', tag_direct:'Напрямую',
    final_h2:'Приватность не должна быть привилегией.', final_sub:'Установите приложение, создайте ключ и подключайтесь меньше чем за минуту.'
  },
  es: {
    nav_features:'Funciones', nav_security:'Seguridad', nav_pricing:'Precios', nav_download:'Descargar', nav_faq:'FAQ', nav_support:'Soporte',
    nav_cta:'Empezar →', hero_badge:'VPN de Nueva Generación', hero_sub:'Privacidad Real. Libertad Sin Límites.',
    hero_desc:'Protege tu conexión, desbloquea internet y mantente anónimo en cualquier lugar y momento.',
    b1:'Cifrado Militar (VLESS + REALITY)', b2:'Servidores Globales Ultrarrápidos',
    b3:'Sin Registros. Ghost Split mantiene tus apps locales', b4:'Accede a contenido restringido sin límites de velocidad',
    cta_primary:'Suscribirse y Descargar →', cta_secondary:'▶ Seguridad y Detalles', avail_for:'Disponible para:',
    mock_connected_pill:'● Conectado', mock_disconnected_pill:'○ Desconectado', mock_route:'Ruta Activa',
    mock_connected:'Conectado', mock_disconnected:'Desconectado', mock_sub:'Seguro · Privado · Anónimo', mock_sub_off:'Toca para simular',
    mock_down:'Descarga', mock_up:'Subida',
    f1_t:'Seguridad Bancaria', f1_d:'Tus datos siguen siendo tuyos con transporte sigiloso VLESS + REALITY.',
    f2_t:'Cobertura Global', f2_d:'Conéctate fácilmente a nodos internacionales de alta velocidad.',
    f3_t:'Velocidad Extrema', f3_d:'Streaming, navegación y descargas sin restricciones.',
    f4_t:'Multiplataforma', f4_d:'APK de Android disponible ahora; iOS y Windows próximamente.',
    f5_t:'Cero Registros y Ghost Split', f5_d:'Bancos y apps locales evitan el túnel automáticamente.',
    sec_badge:'Ventajas de Seguridad e Ingeniería', sec_title:'Diseñado para No Ser Bloqueado',
    sec_sub:'Por qué NEVERDARK funciona donde las VPN tradicionales son bloqueadas o rompen tus apps bancarias.',
    adv1_tag:'Protocolo Sigiloso', adv1_t:'VLESS + REALITY (TLS 1.3)',
    adv1_d:'Las VPN clásicas dejan firmas visibles para cortafuegos DPI. NEVERDARK camufla el tráfico como HTTPS TLS 1.3 estándar.',
    adv2_tag:'Túnel Dividido', adv2_t:'Ghost Split Inteligente',
    adv2_d:'No necesitas apagar la VPN para usar bancos locales o servicios gubernamentales: Ghost Split los excluye automáticamente.',
    adv3_tag:'Cero Identidad', adv3_t:'Claves Anónimas',
    adv3_d:'Sin correo ni teléfono. Tu suscripción usa una clave criptográfica NEVERDARK-... sin registros de navegación.',
    adv4_tag:'Protección de Fugas', adv4_t:'Kill Switch y DNS Cifrado',
    adv4_d:'Bloquea fugas sin cifrar si cae la red y resuelve el DNS dentro del túnel cifrado.',
    adv5_tag:'Resiliencia', adv5_t:'Modo Supervivencia y Route Hunter',
    adv5_d:'Cambia entre Wi-Fi y 4G/LTE sin perder protección ni estabilidad.',
    adv6_tag:'Pago Privado', adv6_t:'USDT, SBP y Transferencia',
    adv6_d:'Paga directamente con USDT (Bybit UID), SBP o transferencia bancaria sin rastreadores.',
    price_badge:'Precios', price_title:'Una clave. Elige cuántos dispositivos.',
    price_sub:'Pago único. Sin renovación automática ni cargos ocultos. Se activa al confirmar el pago.',
    per_1m:'1 mes', per_6m:'6 meses', per_12m:'12 meses', per_month:'/ mes',
    dev_q:'¿Cuántos dispositivos necesitas?', dev_suggest:'{plan} cubre {n} dispositivos.', dev_suggest_max:'Max cubre 10 dispositivos. ¿Necesitas más? Escríbenos.',
    device_sg:'dispositivo', device_pl:'dispositivos', per_device:'por dispositivo', save:'Ahorra {pct}% por dispositivo',
    choose_solo:'Elegir Solo', choose_plus:'Elegir Plus', choose_family:'Elegir Family', choose_max:'Elegir Max',
    best_value:'Mejor valor', coming_soon:'Próximamente',
    plan_solo_d:'Para uso personal.', plan_plus_d:'Para usuarios activos y equipos pequeños.',
    plan_family_d:'Para toda la casa. ¿Dudas? La mayoría elige Family.',
    plan_max_d:'El precio más bajo por dispositivo, para familias y equipos grandes.',
    price_fine:'Todos los planes incluyen todas las funciones. Pago único; compra de nuevo para renovar.',
    as_1_h:'Muévete con tu plan', as_1_p:'¿Perdiste el teléfono? Recupera tu plan con la clave de cuenta.',
    as_2_h:'Sin identidad', as_2_p:'Sin correo ni teléfono vinculados a tu suscripción.',
    as_3_h:'Activación instantánea', as_3_p:'Tu plan se activa al confirmar el pago.',
    as_4_h:'Paga a tu manera', as_4_p:'Cripto, transferencia bancaria y más, según tu moneda.',
    have_code:'¿Tienes un código de acceso?', redeem_btn:'Canjear',
    net_title:'Red Global en Vivo', net_syncing:'Sincronizando nodos en vivo...', refresh_nodes:'↻ Actualizar Nodos',
    dl_badge:'¿Listo para empezar?', dl_title:'Descarga NEVERDARK VPN Hoy',
    dl_sub:'Instala la app y pega tu clave de cuenta (o crea una aquí) para conectarte en segundos.',
    dl_android_sub:'Para Android · APK', dl_android_btn:'Descargar APK', dl_ios_sub:'Para iOS · Pronto', dl_ios_btn:'App Store', dl_win_sub:'Para Windows · Pronto', dl_win_btn:'Cliente Windows',
    faq_badge:'Ayuda y Soluciones', faq_title:'Preguntas Frecuentes',
    faq_sub:'Todo sobre privacidad, pagos, Ghost Split y solución de problemas comunes.',
    faq_cat_all:'Todas', faq_cat_apps:'Apps y Rutas', faq_cat_pay:'Pagos y Claves', faq_cat_tech:'Problemas Técnicos',
    footer_copy:'2026 © OTSI LTD. Todos los derechos reservados.',
    modal_title:'NEVERDARK · Cuenta y Suscripción', modal_your_key:'Tu Clave de Cuenta', modal_not_signed:'Sin sesión iniciada',
    modal_new_key:'+ Nueva Clave', modal_copy:'Copiar', modal_signin:'Entrar', modal_plan:'Plan Seleccionado', modal_period:'Periodo de pago', modal_way:'Método de Pago',
    modal_net:'Red USDT', modal_gen:'Generar Datos de Pago →', modal_send_to:'Envía el monto exacto a:',
    modal_copy_dest:'Copiar Datos', modal_copy_amt:'Copiar Monto', modal_note:'Tu UID de Bybit o referencia bancaria',
    modal_paid:'✓ Ya Pagué', modal_back:'← Elegir otro plan / método',
    sup_title:'Soporte NEVERDARK', sup_desc:'¿Necesitas ayuda con tu clave, pago o instalación de la APK?',
    toast_ios:'La versión iOS está en revisión TestFlight.', toast_win:'Cliente Windows próximamente — ¡Android APK ya disponible!',
    nav_how:'Cómo funciona', nav_ghost:'Ghost Split', cta_tg:'Únete a Telegram',
    prob_eyebrow:'¿Te suena?', prob_h2:'La mayoría de las VPN fallan justo cuando las necesitas',
    prob_sub:'Las conexiones se bloquean, se ralentizan o rompen las apps que usas a diario. NEVERDARK está hecho para evitar las tres cosas.',
    prob_1_tag:'PROBLEMA 01', prob_1_h:'Las bloquean', prob_1_p:'Los protocolos VPN clásicos dejan una firma clara que los filtros de red detectan y cortan con facilidad.',
    prob_2_tag:'PROBLEMA 02', prob_2_h:'Rompen tus apps del día a día', prob_2_p:'Bancos, entregas y servicios públicos suelen fallar con VPN, así que acabas apagándola una y otra vez.',
    prob_3_tag:'PROBLEMA 03', prob_3_h:'Quieren saber quién eres', prob_3_p:'Correo, teléfono, perfil de pago. Tu herramienta de privacidad acaba sabiendo más de ti que nadie.',
    how_eyebrow:'Cómo funciona', how_h2:'Conectado en menos de un minuto', how_sub:'Tres pasos. Sin formularios, sin contraseña y sin esperar correos.',
    step_1_h:'Instala', step_1_p:'Descarga la app desde esta página. No necesitas cuenta de tienda.',
    step_2_h:'Obtén tu clave', step_2_p:'Crea una Account Key dentro de la app. Esa clave es toda tu cuenta.',
    step_3_h:'Pulsa conectar', step_3_p:'Un botón y estarás protegido. Deja la ubicación en Automático y la app elige un servidor activo.',
    gs_eyebrow:'Ghost Split', gs_h2:'Dos mundos, un toque',
    gs_p:'Algunas apps funcionan mejor fuera de la VPN, como bancos, servicios públicos y entregas. Ghost Split las envía directas y el resto por el túnel. Configúralo una vez y olvídate.',
    gs_on:'Ghost Split ACTIVO', gs_hint_on:'Las apps locales funcionan normal. Todo lo demás sigue protegido.',
    gs_hint_off:'Sin Ghost Split, las apps locales suelen rechazar el tráfico VPN y acabas apagando la VPN.',
    lane_1_h:'Redes, noticias, streaming', lane_1_s:'Contenido extranjero y restringido',
    lane_2_h:'Banca y pagos', lane_2_s:'Apps financieras locales',
    lane_3_h:'Servicios públicos y entregas', lane_3_s:'Servicios y dominios locales',
    lane_4_h:'Todo lo demás', lane_4_s:'Cifrado y privado',
    tag_protected:'Protegido', tag_direct:'Directo',
    final_h2:'La privacidad no debería ser un privilegio.', final_sub:'Instala, crea tu clave y conecta. Menos de un minuto.'
  },
  fr: {
    nav_features:'Fonctions', nav_security:'Sécurité', nav_pricing:'Tarifs', nav_download:'Télécharger', nav_faq:'FAQ', nav_support:'Support',
    nav_cta:'Commencer →', hero_badge:'VPN Nouvelle Génération', hero_sub:'Vraie Confidentialité. Liberté Totale.',
    hero_desc:'Sécurisez votre connexion, débloquez internet et restez anonyme partout et à tout moment.',
    b1:'Chiffrement Militaire (VLESS + REALITY)', b2:'Serveurs Mondiaux Ultra-Rapides',
    b3:'Zéro Log. Ghost Split préserve vos apps locales', b4:'Accès sans limites de vitesse',
    cta_primary:'S’abonner et Télécharger →', cta_secondary:'▶ Sécurité et Détails', avail_for:'Disponible pour :',
    mock_connected_pill:'● Connecté', mock_disconnected_pill:'○ Déconnecté', mock_route:'Route Active',
    mock_connected:'Connecté', mock_disconnected:'Déconnecté', mock_sub:'Sécurisé · Privé · Anonyme', mock_sub_off:'Appuyez pour tester',
    mock_down:'Téléchargement', mock_up:'Envoi',
    f1_t:'Sécurité Bancaire', f1_d:'Vos données restent privées grâce au transport furtif VLESS + REALITY.',
    f2_t:'Couverture Mondiale', f2_d:'Connectez-vous aux nœuds internationaux haute vitesse.',
    f3_t:'Ultra Rapide', f3_d:'Streaming et téléchargements sans bridage.',
    f4_t:'Multi-Plateforme', f4_d:'APK Android disponible ; iOS et Windows bientôt.',
    f5_t:'Zéro Log & Ghost Split', f5_d:'Banques et apps locales contournent le tunnel automatiquement.',
    sec_badge:'Sécurité & Ingénierie', sec_title:'Conçu pour Rester Indétectable',
    sec_sub:'Pourquoi NEVERDARK fonctionne là où les VPN classiques sont bloqués.',
    adv1_tag:'Protocole Furtif', adv1_t:'VLESS + REALITY (TLS 1.3)',
    adv1_d:'Camoufle votre trafic en HTTPS TLS 1.3 standard pour contourner les pare-feu DPI.',
    adv2_tag:'Split Tunneling', adv2_t:'Ghost Split Automatique',
    adv2_d:'Exclut automatiquement vos applications bancaires et services locaux sans couper le VPN.',
    adv3_tag:'Zéro Identité', adv3_t:'Clés Anonymes',
    adv3_d:'Aucun email ni téléphone requis. Aucun journal de navigation conservé.',
    adv4_tag:'Anti-Fuite', adv4_t:'Kill Switch & Protection DNS',
    adv4_d:'Bloque les fuites en cas de coupure réseau et chiffre toutes vos requêtes DNS.',
    adv5_tag:'Résilience', adv5_t:'Mode Survie & Route Hunter',
    adv5_d:'Basculer entre Wi-Fi et 4G/5G reste fluide et protégé.',
    adv6_tag:'Paiement Privé', adv6_t:'Crypto USDT, SBP & Virement',
    adv6_d:'Payez directement sans traceurs publicitaires tiers.',
    price_badge:'Tarifs', price_title:'Une clé. Choisissez le nombre d’appareils.',
    price_sub:'Paiement unique. Sans reconduction ni frais cachés. Activé dès la confirmation du paiement.',
    per_1m:'1 mois', per_6m:'6 mois', per_12m:'12 mois', per_month:'/ mois',
    dev_q:'Combien d’appareils vous faut-il ?', dev_suggest:'{plan} couvre {n} appareils.', dev_suggest_max:'Max couvre 10 appareils. Besoin de plus ? Écrivez-nous.',
    device_sg:'appareil', device_pl:'appareils', per_device:'par appareil', save:'Économisez {pct}% par appareil',
    choose_solo:'Choisir Solo', choose_plus:'Choisir Plus', choose_family:'Choisir Family', choose_max:'Choisir Max',
    best_value:'Le meilleur choix', coming_soon:'Bientôt',
    plan_solo_d:'Pour un usage personnel.', plan_plus_d:'Pour les utilisateurs actifs et les petites équipes.',
    plan_family_d:'Pour tout le foyer. Un doute ? La plupart choisissent Family.',
    plan_max_d:'Le prix par appareil le plus bas, pour les grandes familles et équipes.',
    price_fine:'Toutes les fonctions dans chaque offre. Paiement unique, rachetez pour prolonger.',
    as_1_h:'Changez d’appareil', as_1_p:'Téléphone perdu ? Restaurez votre offre avec votre clé de compte.',
    as_2_h:'Sans identité', as_2_p:'Aucun e-mail ni téléphone lié à votre abonnement.',
    as_3_h:'Activation immédiate', as_3_p:'Votre offre démarre dès la confirmation du paiement.',
    as_4_h:'Payez comme vous voulez', as_4_p:'Crypto, virement bancaire et plus, selon votre devise.',
    have_code:'Vous avez un code d’accès ?', redeem_btn:'Activer',
    net_title:'Réseau Mondial en Direct', net_syncing:'Synchronisation des serveurs...', refresh_nodes:'↻ Actualiser',
    dl_badge:'Prêt à commencer ?', dl_title:'Téléchargez NEVERDARK VPN',
    dl_sub:'Installez l’application et collez votre clé de compte pour vous connecter.',
    dl_android_sub:'Pour Android · APK', dl_android_btn:'Télécharger APK', dl_ios_sub:'Pour iOS · Bientôt', dl_ios_btn:'App Store', dl_win_sub:'Pour Windows · Bientôt', dl_win_btn:'Client Windows',
    faq_badge:'Aide & Dépannage', faq_title:'Questions Fréquentes',
    faq_sub:'Tout savoir sur la sécurité, les paiements et le dépannage.',
    faq_cat_all:'Toutes', faq_cat_apps:'Apps & Routage', faq_cat_pay:'Paiements & Clés', faq_cat_tech:'Dépannage',
    footer_copy:'2026 © OTSI LTD. Tous droits réservés.',
    modal_title:'NEVERDARK · Compte & Abonnement', modal_your_key:'Votre Clé de Compte', modal_not_signed:'Non connecté',
    modal_new_key:'+ Nouvelle Clé', modal_copy:'Copier', modal_signin:'Connexion', modal_plan:'Offre Choisie', modal_period:'Période de facturation', modal_way:'Paiement',
    modal_net:'Réseau USDT', modal_gen:'Générer les détails →', modal_send_to:'Envoyez le montant exact à :',
    modal_copy_dest:'Copier Détails', modal_copy_amt:'Copier Montant', modal_note:'Votre UID Bybit ou référence bancaire',
    modal_paid:'✓ Paiement Envoyé', modal_back:'← Changer d’offre',
    sup_title:'Support NEVERDARK', sup_desc:'Besoin d’aide pour votre clé, paiement ou APK ?',
    toast_ios:'Version iOS en cours de validation TestFlight.', toast_win:'Client Windows bientôt disponible.',
    nav_how:'Fonctionnement', nav_ghost:'Ghost Split', cta_tg:'Rejoindre Telegram',
    prob_eyebrow:'Ça vous dit quelque chose ?', prob_h2:'La plupart des VPN lâchent quand vous en avez besoin',
    prob_sub:'Connexions bloquées, ralenties ou applications quotidiennes cassées. NEVERDARK évite ces trois pièges.',
    prob_1_tag:'PROBLÈME 01', prob_1_h:'Ils sont bloqués', prob_1_p:'Les protocoles VPN classiques ont une signature visible, facilement coupée par les filtres.',
    prob_2_tag:'PROBLÈME 02', prob_2_h:'Ils cassent vos apps locales', prob_2_p:'Banques, livraisons et services publics refusent souvent le VPN, vous le coupez sans arrêt.',
    prob_3_tag:'PROBLÈME 03', prob_3_h:'Ils veulent savoir qui vous êtes', prob_3_p:'E-mail, téléphone, profil bancaire : votre outil de confidentialité en sait trop sur vous.',
    how_eyebrow:'Fonctionnement', how_h2:'Connecté en moins d’une minute', how_sub:'Trois étapes. Sans formulaire ni mot de passe.',
    step_1_h:'Installer', step_1_p:'Téléchargez l’app depuis cette page. Aucun compte de store requis.',
    step_2_h:'Obtenir votre clé', step_2_p:'Créez une Account Key dans l’app. Cette clé est tout votre compte.',
    step_3_h:'Appuyer sur connecter', step_3_p:'Un seul bouton et vous êtes protégé. Laissez la localisation sur Automatique.',
    gs_eyebrow:'Ghost Split', gs_h2:'Deux mondes, un geste',
    gs_p:'Certaines apps fonctionnent mieux hors VPN : banques, services publics, livraisons. Ghost Split les fait passer en direct et protège le reste.',
    gs_on:'Ghost Split ACTIVÉ', gs_hint_on:'Les apps locales fonctionnent normalement. Le reste reste protégé.',
    gs_hint_off:'Sans Ghost Split, les apps locales refusent souvent le trafic VPN et vous finissez par couper la VPN.',
    lane_1_h:'Réseaux, actus, streaming', lane_1_s:'Contenu étranger et restreint',
    lane_2_h:'Banque et paiements', lane_2_s:'Apps financières locales',
    lane_3_h:'Services publics et livraisons', lane_3_s:'Services et domaines locaux',
    lane_4_h:'Tout le reste', lane_4_s:'Chiffré et privé',
    tag_protected:'Protégé', tag_direct:'Direct',
    final_h2:'La confidentialité ne devrait pas être un privilège.', final_sub:'Installez, créez votre clé, connectez-vous. Moins d’une minute.'
  },
  tr: {
    nav_features:'Özellikler', nav_security:'Güvenlik', nav_pricing:'Fiyatlar', nav_download:'İndir', nav_faq:'SSS', nav_support:'Destek',
    nav_cta:'Başla →', hero_badge:'Yeni Nesil VPN', hero_sub:'Gerçek Gizlilik. Sınırsız Özgürlük.',
    hero_desc:'Bağlantınızı güvence altına alın, internetin kilidini açın ve her yerde anonim kalın.',
    b1:'Askeri Düzey Şifreleme (VLESS + REALITY)', b2:'Ultra Hızlı Küresel Sunucular',
    b3:'Kayıt Yok. Ghost Split yerel uygulamaları korur', b4:'Hız sınırı olmadan erişim',
    cta_primary:'Abone Ol ve İndir →', cta_secondary:'▶ Güvenlik ve Detaylar', avail_for:'Platformlar:',
    mock_connected_pill:'● Bağlı', mock_disconnected_pill:'○ Bağlı Değil', mock_route:'Aktif Tünel',
    mock_connected:'Bağlı', mock_disconnected:'Bağlı Değil', mock_sub:'Güvenli · Gizli · Anonim', mock_sub_off:'Test etmek için dokun',
    mock_down:'İndirme', mock_up:'Yükleme',
    f1_t:'Banka Düzeyi Güvenlik', f1_d:'VLESS + REALITY gizli taşıma ile verileriniz güvende kalır.',
    f2_t:'Küresel Kapsama', f2_d:'Yüksek hızlı uluslararası sunuculara bağlanın.',
    f3_t:'Çok Hızlı', f3_d:'Kısıtlama olmadan izleyin ve indirin.',
    f4_t:'Çoklu Platform', f4_d:'Android APK yayında; iOS ve Windows yakında.',
    f5_t:'Sıfır Kayıt ve Ghost Split', f5_d:'Yerel bankalar ve uygulamalar tüneli otomatik atlar.',
    sec_badge:'Güvenlik Avantajları', sec_title:'Engellenmeyecek Şekilde Tasarlandı',
    sec_sub:'Klasik VPN protokollerinin engellendiği yerlerde NEVERDARK neden sorunsuz çalışır.',
    adv1_tag:'Gizli Protokol', adv1_t:'VLESS + REALITY (TLS 1.3)',
    adv1_d:'Trafiği standart HTTPS TLS 1.3 gibi göstererek DPI engellerini aşar.',
    adv2_tag:'Akıllı Bölünmüş Tünel', adv2_t:'Ghost Split Otomatik Atlama',
    adv2_d:'Yerel banka ve devlet uygulamalarını otomatik olarak doğrudan bağlar.',
    adv3_tag:'Sıfır Kimlik', adv3_t:'Anonim Hesap Anahtarları',
    adv3_d:'E-posta veya telefon gerekmez. Trafik ve DNS kaydı tutulmaz.',
    adv4_tag:'Sızıntı Koruması', adv4_t:'Kill Switch ve DNS Koruması',
    adv4_d:'Bağlantı kesilirse şifresiz sızıntıyı önler.',
    adv5_tag:'Dayanıklılık', adv5_t:'Survival Mode & Route Hunter',
    adv5_d:'Wi-Fi ve mobil veri geçişlerinde bağlantıyı korur.',
    adv6_tag:'Özel Ödeme', adv6_t:'USDT, SBP ve Banka Havalesi',
    adv6_d:'Üçüncü taraf takipçiler olmadan doğrudan ödeme yapın.',
    price_badge:'Fiyatlar', price_title:'Tek anahtar. Cihaz sayısını siz seçin.',
    price_sub:'Tek seferlik ödeme. Otomatik yenileme ve gizli ücret yok. Ödeme onaylanınca etkinleşir.',
    per_1m:'1 ay', per_6m:'6 ay', per_12m:'12 ay', per_month:'/ ay',
    dev_q:'Kaç cihaza ihtiyacınız var?', dev_suggest:'{plan} {n} cihazı kapsar.', dev_suggest_max:'Max 10 cihazı kapsar. Daha fazlası için bize yazın.',
    device_sg:'cihaz', device_pl:'cihaz', per_device:'cihaz başına', save:'Cihaz başına %{pct} tasarruf',
    choose_solo:'Solo Seç', choose_plus:'Plus Seç', choose_family:'Family Seç', choose_max:'Max Seç',
    best_value:'En iyi değer', coming_soon:'Yakında',
    plan_solo_d:'Kişisel kullanım için.', plan_plus_d:'Yoğun kullanıcılar ve küçük ekipler için.',
    plan_family_d:'Tüm ev için. Kararsız mısınız? Çoğu kişi Family seçiyor.',
    plan_max_d:'Cihaz başına en düşük fiyat; büyük aileler ve ekipler için.',
    price_fine:'Her planda tüm özellikler var. Tek seferlik ödeme; yenilemek için tekrar satın alın.',
    as_1_h:'Cihaz değiştirin', as_1_p:'Telefonunuzu mu kaybettiniz? Hesap anahtarınızla planınızı geri yükleyin.',
    as_2_h:'Kimlik gerekmez', as_2_p:'Aboneliğinize bağlı e-posta veya telefon yok.',
    as_3_h:'Anında aktivasyon', as_3_p:'Ödeme onaylandığı anda planınız açılır.',
    as_4_h:'Dilediğiniz gibi ödeyin', as_4_p:'Kripto, banka havalesi ve daha fazlası; para birimine göre.',
    have_code:'Erişim veya Hediye Kodunuz Var mı?', redeem_btn:'Kullan',
    net_title:'Canlı Küresel Sunucu Ağı', net_syncing:'Sunucular senkronize ediliyor...', refresh_nodes:'↻ Sunucuları Yenile',
    dl_badge:'Başlamaya Hazır mısınız?', dl_title:'NEVERDARK VPN İndirin',
    dl_sub:'Uygulamayı kurun ve Hesap Anahtarınızı yapıştırarak saniyeler içinde bağlanın.',
    dl_android_sub:'Android İçin · APK', dl_android_btn:'APK İndir', dl_ios_sub:'iOS İçin · Yakında', dl_ios_btn:'App Store', dl_win_sub:'Windows İçin · Yakında', dl_win_btn:'Windows İstemcisi',
    faq_badge:'Yardım ve Sorun Giderme', faq_title:'Sıkça Sorulan Sorular',
    faq_sub:'Gizlilik, ödemeler, Ghost Split ve bağlantı sorunları hakkında her şey.',
    faq_cat_all:'Tümü', faq_cat_apps:'Uygulamalar ve Yönlendirme', faq_cat_pay:'Ödeme ve Anahtarlar', faq_cat_tech:'Sorun Giderme',
    footer_copy:'2026 © OTSI LTD. Tüm hakları saklıdır.',
    modal_title:'NEVERDARK · Hesap ve Abonelik', modal_your_key:'Hesap Anahtarınız', modal_not_signed:'Giriş yapılmadı',
    modal_new_key:'+ Yeni Anahtar', modal_copy:'Kopyala', modal_signin:'Giriş Yap', modal_plan:'Seçilen Plan', modal_period:'Ödeme dönemi', modal_way:'Ödeme Yöntemi',
    modal_net:'USDT Ağı', modal_gen:'Ödeme Bilgisi Oluştur →', modal_send_to:'Tam tutarı gönderin:',
    modal_copy_dest:'Bilgileri Kopyala', modal_copy_amt:'Tutarı Kopyala', modal_note:'Bybit UID veya banka referansı',
    modal_paid:'✓ Ödemeyi Gönderdim', modal_back:'← Başka Plan Seç',
    sup_title:'NEVERDARK Destek', sup_desc:'Hesap anahtarı, ödeme onayı veya APK kurulumu için yardım mı gerekiyor?',
    toast_ios:'iOS sürümü TestFlight incelemesinde.', toast_win:'Windows istemcisi yakında — Android APK yayında!',
    nav_how:'Nasıl çalışır', nav_ghost:'Ghost Split', cta_tg:'Telegram’a katıl',
    prob_eyebrow:'Tanıdık geldi mi?', prob_h2:'Çoğu VPN tam ihtiyacınız olduğunda çöker',
    prob_sub:'Bağlantılar engellenir, yavaşlatılır veya her gün kullandığınız uygulamaları bozar. NEVERDARK üçünü de önlemek için tasarlandı.',
    prob_1_tag:'SORUN 01', prob_1_h:'Engelleniyorlar', prob_1_p:'Klasik VPN protokolleri belirgin bir imza bırakır; ağ filtreleri onları kolayca görüp keser.',
    prob_2_tag:'SORUN 02', prob_2_h:'Günlük uygulamalarınızı bozuyorlar', prob_2_p:'Bankalar, kargo ve kamu servisleri VPN ile çalışmayı reddeder; sürekli açıp kapatırsınız.',
    prob_3_tag:'SORUN 03', prob_3_h:'Kim olduğunuzu bilmek istiyorlar', prob_3_p:'E-posta, telefon, ödeme profili. Gizlilik aracınız sizi herkesten çok tanır.',
    how_eyebrow:'Nasıl çalışır', how_h2:'Bir dakikadan kısa sürede bağlanın', how_sub:'Üç adım. Form yok, şifre yok, e-posta bekleme yok.',
    step_1_h:'Kur', step_1_p:'Uygulamayı bu sayfadan indirin. Mağaza hesabı gerekmez.',
    step_2_h:'Anahtarını al', step_2_p:'Uygulama içinde Account Key oluşturun. Bu anahtar tüm hesabınızdır.',
    step_3_h:'Bağlan’a dokun', step_3_p:'Tek düğme ve korunuyorsunuz. Konumu Otomatik bırakın, uygulama canlı sunucu seçsin.',
    gs_eyebrow:'Ghost Split', gs_h2:'İki dünya, tek dokunuş',
    gs_p:'Bazı uygulamalar VPN dışında daha iyi çalışır: bankalar, kamu servisleri, kargo. Ghost Split onları doğrudan gönderir, gerisini tünelden geçirir.',
    gs_on:'Ghost Split AÇIK', gs_hint_on:'Yerel uygulamalar normal çalışır. Geri kalan her şey korunur.',
    gs_hint_off:'Ghost Split olmadan yerel uygulamalar VPN trafiğini reddeder ve VPN’i kapatmak zorunda kalırsınız.',
    lane_1_h:'Sosyal, haber, video', lane_1_s:'Yabancı ve kısıtlı içerik',
    lane_2_h:'Bankacılık ve ödemeler', lane_2_s:'Yerel finans uygulamaları',
    lane_3_h:'Kamu ve kargo', lane_3_s:'Yerel servisler ve alan adları',
    lane_4_h:'Geri kalan her şey', lane_4_s:'Şifreli ve özel',
    tag_protected:'Korumalı', tag_direct:'Doğrudan',
    final_h2:'Gizlilik bir ayrıcalık olmamalı.', final_sub:'Kurun, anahtarınızı oluşturun, bağlanın. Bir dakikadan kısa sürer.'
  }
};

const FAQ_DATA = [
  {
    cat:'apps',
    q:{
      en:'Do Gosuslugi, Sberbank, T-Bank, Ozon, Avito, and .ru apps keep working while VPN is ON?',
      ru:'Работают ли Госуслуги, Сбербанк, Т-Банк, Ozon, Avito и .ru-сайты при включённом VPN?',
      es:'¿Siguen funcionando Gosuslugi, bancos locales y apps .ru con la VPN encendida?',
      fr:'Les applications bancaires locales et .ru fonctionnent-elles avec le VPN actif ?',
      tr:'VPN açıkken yerel bankalar, e-devlet ve .ru uygulamaları çalışmaya devam eder mi?'
    },
    a:{
      en:'Yes. NEVERDARK uses Ghost Split to automatically exclude native Russian apps (Gosuslugi / ru.rostel, Sberbank, T-Bank, Alfa-Bank, Ozon, Avito, Wildberries, Yandex, RuStore, etc.) and routes .ru, .su, and .рф domains directly. Make sure Ghost Split is ON in the app and reconnect once after updating.',
      ru:'Да. Функция Ghost Split автоматически исключает российские приложения (Госуслуги / ru.rostel, Сбербанк, Т-Банк, Альфа-Банк, Ozon, Avito, Wildberries, Яндекс, RuStore и другие ru.*) и направляет домены .ru, .su и .рф напрямую. Убедитесь, что тумблер Ghost Split включён, и переподключитесь.',
      es:'Sí. Ghost Split excluye automáticamente las aplicaciones locales y enruta los dominios .ru/.su/.рф de forma directa.',
      fr:'Oui. Ghost Split exclut automatiquement les applications locales et route les domaines .ru/.su/.рф en direct.',
      tr:'Evet. Ghost Split yerel uygulamaları otomatik olarak tünel dışında bırakır ve .ru/.su/.рф alan adlarını doğrudan yönlendirir.'
    }
  },
  {
    cat:'apps',
    q:{
      en:'Why did my IP address or website region not change when I tapped a country?',
      ru:'Почему IP-адрес или регион на сайте не изменился после выбора страны?',
      es:'¿Por qué no cambió mi IP al elegir un país?',
      fr:'Pourquoi mon IP n’a-t-elle pas changé en choisissant un pays ?',
      tr:'Ülke seçtiğimde IP adresim neden değişmedi?'
    },
    a:{
      en:'Only countries marked "Live" in the country picker have an active exit server. Countries marked "No Server" cannot route traffic yet. After selecting a Live country, wait 1–2 seconds for the tunnel to reconnect, then refresh the website or clear its cookies/cache (some apps cache your previous IP/GPS location).',
      ru:'Изменить IP могут только страны со статусом «Live» в списке серверов. Страны без активного сервера («No Server») не выбраны для маршрутизации. После переключения на страну со статусом Live подождите 1–2 секунды для переподключения и обновите сайт/приложение (некоторые сервисы кэшируют старый IP или геолокацию).',
      es:'Solo los países marcados como "Live" tienen un servidor activo. Tras elegir uno, espera 1–2 segundos y recarga el sitio.',
      fr:'Seuls les pays marqués « Live » disposent d’un serveur actif. Attendez 1 à 2 secondes après reconnexion et actualisez la page.',
      tr:'Yalnızca "Live" olarak işaretli ülkelerde aktif çıkış sunucusu vardır. Seçtikten sonra 1–2 saniye bekleyip sayfayı yenileyin.'
    }
  },
  {
    cat:'apps',
    q:{
      en:'Can a website/exchange (like Bybit) still detect my old location via GPS or browser cache?',
      ru:'Может ли сайт или биржа (например, Bybit) всё равно определять старую локацию?',
      es:'¿Un sitio o exchange puede detectar mi ubicación anterior por caché o GPS?',
      fr:'Un site ou exchange peut-il encore détecter mon ancienne position via le cache ou le GPS ?',
      tr:'Bir web sitesi veya borsa önbellek/GPS nedeniyle eski konumumu görebilir mi?'
    },
    a:{
      en:'Yes. Mobile apps and browsers sometimes cache your previous session or request Android GPS location. Force-close the target app before connecting to NEVERDARK, connect to an allowed Live country (e.g., Singapore for Bybit), and reopen the app.',
      ru:'Да. Мобильные приложения и браузеры часто кэшируют прошлую сессию или запрашивают GPS. Закройте целевое приложение полностью, подключитесь в NEVERDARK к разрешённой стране (например, Сингапур для Bybit) и только потом откройте его снова.',
      es:'Sí. Cierra completamente la app destino, conéctate primero a un país Live permitido (por ejemplo Singapur) y vuelve a abrirla.',
      fr:'Oui. Fermez complètement l’application cible, connectez-vous d’abord à un pays Live autorisé (ex. Singapour) puis rouvrez-la.',
      tr:'Evet. Hedef uygulamayı tamamen kapatın, önce izin verilen bir Live ülkeye bağlanın ve ardından uygulamayı tekrar açın.'
    }
  },
  {
    cat:'pay',
    q:{
      en:'How do I subscribe, pay, and activate my NEVERDARK Account Key?',
      ru:'Как оформить подписку, оплатить и активировать ключ аккаунта?',
      es:'¿Cómo me suscribo, pago y activo mi clave de cuenta?',
      fr:'Comment s’abonner, payer et activer ma clé de compte ?',
      tr:'Nasıl abone olurum, ödeme yaparım ve hesap anahtarımı etkinleştiririm?'
    },
    a:{
      en:'Click "Subscribe Now", generate (or paste) your NEVERDARK-... Account Key, choose USDT (Bybit UID), RUB SBP, or NGN transfer, send the exact shown amount (including decimals/kopeks so our system matches your order), and tap "I\'ve Sent Payment". Once confirmed, your key activates automatically.',
      ru:'Нажмите «Оформить подписку», создайте или вставьте ключ NEVERDARK-..., выберите USDT (Bybit UID), СБП или NGN, переведите точную сумму до копеек/десятичных знаков (это уникальный идентификатор заказа) и нажмите «Я оплатил(а)». После подтверждения дни сразу начислятся на ключ.',
      es:'Pulsa "Suscribirse", genera tu clave NEVERDARK-..., envía el monto exacto y pulsa "Ya Pagué".',
      fr:'Cliquez sur « S’abonner », générez votre clé, envoyez le montant exact puis cliquez sur « Paiement Envoyé ».',
      tr:'"Abone Ol"a tıklayın, anahtarınızı oluşturun, gösterilen tam tutarı gönderin ve "Ödemeyi Gönderdim"e basın.'
    }
  },
  {
    cat:'pay',
    q:{
      en:'Why is the payment amount slightly unusual (e.g. 750.01 RUB or 8.003 USDT)?',
      ru:'Почему сумма к оплате с копейками или тысячными долями (например, 750.01 ₽ или 8.003 USDT)?',
      es:'¿Por qué el monto tiene decimales únicos (ej. 8.003 USDT)?',
      fr:'Pourquoi le montant comporte-t-il des décimales uniques ?',
      tr:'Ödeme tutarında neden küsuratlı ondalık var?'
    },
    a:{
      en:'Those last digits uniquely identify your order without needing an external tracking payment gateway. Always send the exact amount displayed on screen.',
      ru:'Последние цифры позволяют однозначно сопоставить ваш перевод с заказом без сторонних платёжных агрегаторов. Всегда переводите точную сумму, указанную на экране.',
      es:'Esos dígitos finales identifican tu pedido de forma privada y exacta.',
      fr:'Ces derniers chiffres identifient votre commande de manière privée.',
      tr:'Bu son rakamlar siparişinizi üçüncü taraf takipçiler olmadan benzersiz şekilde eşleştirir.'
    }
  },
  {
    cat:'pay',
    q:{
      en:'What if I sent a slightly different amount, forgot to tap "I\'ve Sent Payment", or it is taking longer?',
      ru:'Что делать, если я перевёл другую сумму, забыл нажать «Я оплатил(а)» или подтверждение задерживается?',
      es:'¿Qué hago si envié otro monto u olvidé confirmar el pago?',
      fr:'Que faire si j’ai envoyé un autre montant ou oublié de confirmer ?',
      tr:'Farklı bir tutar gönderirsem veya onaylamayı unutursam ne olur?'
    },
    a:{
      en:'Enter your Bybit UID, sender name, or last 4 digits in the reference note field and click "I\'ve Sent Payment". Our owner console supports partial/unmatched manual matching so your days can still be credited after verification.',
      ru:'Укажите ваш UID Bybit, имя отправителя или последние 4 цифры в поле комментария и нажмите «Я оплатил(а)». Администратор может вручную сопоставить или частично зачесть платёж в консоли.',
      es:'Indica tu UID de Bybit o la referencia en la nota y pulsa confirmar; el administrador puede conciliarlo manualmente.',
      fr:'Indiquez votre UID Bybit ou la référence et confirmez ; l’administrateur peut rapprocher le paiement manuellement.',
      tr:'Bybit UID’nizi veya son 4 haneyi not alanına yazıp onaylayın; yönetici ödemeyi manuel olarak eşleştirebilir.'
    }
  },
  {
    cat:'pay',
    q:{
      en:'How do I transfer my subscription to a new phone or recover it after reinstalling?',
      ru:'Как перенести подписку на другой телефон или восстановить её после переустановки?',
      es:'¿Cómo transfiero mi suscripción a otro teléfono?',
      fr:'Comment transférer mon abonnement vers un autre téléphone ?',
      tr:'Aboneliğimi yeni bir telefona nasıl taşırım?'
    },
    a:{
      en:'Copy and save your NEVERDARK-... Account Key in a safe place. On any new device, open the Account tab, paste your Account Key, and tap Sign In — your remaining subscription days sync immediately.',
      ru:'Сохраните ваш ключ NEVERDARK-... в надёжном месте. На новом устройстве откройте вкладку «Аккаунт», вставьте ключ и нажмите «Войти» — оставшиеся дни подписки восстановятся мгновенно.',
      es:'Guarda tu clave NEVERDARK-... y pégala en la pestaña Cuenta del nuevo dispositivo.',
      fr:'Conservez votre clé NEVERDARK-... et collez-la dans l’onglet Compte du nouvel appareil.',
      tr:'NEVERDARK-... anahtarınızı kaydedin ve yeni cihazdaki Hesap sekmesine yapıştırın.'
    }
  },
  {
    cat:'tech',
    q:{
      en:'The VPN disconnects when my phone screen locks or sleeps. How do I fix this?',
      ru:'VPN отключается, когда экран телефона гаснет или устройство переходит в спящий режим. Как исправить?',
      es:'La VPN se desconecta cuando se apaga la pantalla. ¿Cómo lo soluciono?',
      fr:'Le VPN se déconnecte quand l’écran s’éteint. Comment régler cela ?',
      tr:'Telefon ekranı kapandığında VPN kesiliyor. Nasıl düzeltirim?'
    },
    a:{
      en:'Android OEMs (Tecno, Infinix, Xiaomi, Samsung, Huawei) aggressively kill background VPN apps to save battery. Go to Android Settings → Apps → NEVERDARK → Battery and set it to "Unrestricted" (or disable battery optimization), and enable Survival Mode inside NEVERDARK Settings.',
      ru:'Оболочки Android (Tecno/HiOS, Infinix, Xiaomi/HyperOS, Samsung, Huawei) часто завершают фоновые процессы для экономии батареи. Откройте Настройки Android → Приложения → NEVERDARK → Батарея → «Без ограничений» и включите Survival Mode в настройках NEVERDARK.',
      es:'Configura la batería de NEVERDARK en "Sin restricciones" en los ajustes de Android y activa Survival Mode.',
      fr:'Réglez la batterie de NEVERDARK sur « Sans restriction » dans Android et activez le Mode Survie.',
      tr:'Android Ayarları → Uygulamalar → NEVERDARK → Pil kısmını "Kısıtlama yok" yapın ve Survival Mode’u açın.'
    }
  },
  {
    cat:'tech',
    q:{
      en:'My connection shows "Connected" but pages will not load on mobile data (4G/LTE).',
      ru:'Статус «Подключено», но сайты не открываются через мобильный интернет (4G/LTE).',
      es:'Dice "Conectado" pero no cargan páginas en datos móviles 4G/LTE.',
      fr:'Il indique « Connecté » mais rien ne charge en 4G/LTE.',
      tr:'"Bağlı" görünüyor ancak mobil veride sayfalar açılmıyor.'
    },
    a:{
      en:'Disconnect and reconnect once after switching from Wi-Fi to mobile data, or enable Survival Mode in Settings. If a specific carrier filters a node, switch to Automatic (Smart) or another Live node.',
      ru:'При переходе с Wi-Fi на 4G/LTE переподключитесь один раз или включите Survival Mode в настройках. Также попробуйте выбрать «Automatic (Smart)» или другой узел со статусом Live.',
      es:'Desconecta y vuelve a conectar al cambiar de Wi-Fi a 4G/LTE, o activa Survival Mode.',
      fr:'Déconnectez-vous puis reconnectez-vous après le passage en 4G/LTE, ou activez le Mode Survie.',
      tr:'Wi-Fi’dan mobil veriye geçtikten sonra bağlantıyı kesip yeniden bağlanın veya Survival Mode’u açın.'
    }
  },
  {
    cat:'tech',
    q:{
      en:'Android warns about "Unknown source" or Play Protect when installing the APK. Is it safe?',
      ru:'Android предупреждает о «Неизвестном источнике» при установке APK. Это безопасно?',
      es:'Android muestra aviso de "Origen desconocido" al instalar la APK. ¿Es seguro?',
      fr:'Android affiche un avertissement « Source inconnue » pour l’APK. Est-ce sûr ?',
      tr:'APK kurarken Android "Bilinmeyen kaynak" uyarısı veriyor. Güvenli mi?'
    },
    a:{
      en:'Yes. Android shows that standard prompt for any app downloaded outside Google Play. Always download NEVERDARK directly from https://api.otsi.cc or https://otsi.cc/downloads/neverdark-vpn/neverdark-vpn-release.apk and allow installation from your browser once.',
      ru:'Да. Это стандартное предупреждение Android для любых APK, скачанных напрямую с сайта разработчика, а не из Google Play. Скачивайте APK только с официальных страниц https://api.otsi.cc или otsi.cc и разрешите установку в настройках браузера.',
      es:'Sí, es el aviso estándar de Android fuera de Google Play. Descarga siempre desde api.otsi.cc / otsi.cc.',
      fr:'Oui, c’est l’avertissement standard Android hors Google Play. Téléchargez uniquement depuis api.otsi.cc / otsi.cc.',
      tr:'Evet, Google Play dışından indirilen tüm APK dosyalarında görülen standart Android uyarısıdır. Yalnızca resmi sitemizden indirin.'
    }
  },
  {
    cat:'tech',
    q:{
      en:'Do you keep any traffic logs, DNS queries, or personal user records?',
      ru:'Ведёте ли вы логи трафика, DNS-запросов или персональных данных?',
      es:'¿Guardan registros de tráfico, DNS o datos personales?',
      fr:'Conservez-vous des journaux de trafic, DNS ou données personnelles ?',
      tr:'Trafik kaydı, DNS sorgusu veya kişisel veri tutuyor musunuz?'
    },
    a:{
      en:'No. NEVERDARK does not log browsing history, DNS lookups, or destination IPs, and does not require your email or phone number to create an Account Key.',
      ru:'Нет. NEVERDARK не записывает историю посещённых сайтов, DNS-запросы и целевые IP-адреса, а для создания ключа не требуются ни email, ни номер телефона.',
      es:'No. NEVERDARK no registra tu navegación, DNS ni exige correo o teléfono.',
      fr:'Non. NEVERDARK n’enregistre ni votre navigation ni vos requêtes DNS et ne demande ni email ni téléphone.',
      tr:'Hayır. NEVERDARK gezinme geçmişini veya DNS sorgularını kaydetmez ve e-posta/telefon istemez.'
    }
  }
];

function tr(k){
  return (I18N[currentLang] && I18N[currentLang][k]) || I18N.en[k] || k;
}

function toggleLangMenu(e){
  if(e) e.stopPropagation();
  document.getElementById('langMenu').classList.toggle('open');
}
document.addEventListener('click', ()=>{
  const m = document.getElementById('langMenu');
  if(m) m.classList.remove('open');
});

function setLang(lang){
  if(!I18N[lang]) lang = 'en';
  currentLang = lang;
  document.documentElement.lang = lang;
  document.getElementById('langLabel').textContent = lang.toUpperCase();
  document.querySelectorAll('.lang-opt').forEach(b=>{
    b.classList.toggle('active', b.getAttribute('data-lang') === lang);
  });
  document.querySelectorAll('[data-i18n]').forEach(el=>{
    const k = el.getAttribute('data-i18n');
    const val = tr(k);
    if(val) el.textContent = val;
  });
  // Update dynamic components too
  updateMockLabels();
  updateGhostState();
  renderPricing();
  renderNodes();
  renderFaq();
  refreshAcctHeader();
}

function toast(msg){
  const t = document.getElementById('toast');
  t.textContent = msg; t.style.display = 'block';
  clearTimeout(window._toastT);
  window._toastT = setTimeout(()=>t.style.display='none', 3800);
}
function copyText(txt){
  if(!txt) return;
  navigator.clipboard.writeText(txt).then(()=>toast('Copied'));
}
function openModal(id){ document.getElementById(id).classList.add('open'); }
function closeModal(id){ document.getElementById(id).classList.remove('open'); }
function openSupportModal(e){ if(e) e.preventDefault(); openModal('supportModal'); }

function getAcctKey(){ return localStorage.getItem('nd_acct_key') || ''; }
function setAcctKey(k){
  if(k) localStorage.setItem('nd_acct_key', k);
  refreshAcctHeader();
}

async function refreshAcctHeader(){
  const k = getAcctKey();
  const btn = document.getElementById('accountHeaderBtn');
  const disp = document.getElementById('acctKeyDisplay');
  const stat = document.getElementById('acctStatusDisplay');
  if(!k){
    disp.textContent = tr('modal_not_signed');
    stat.textContent = '';
    btn.innerHTML = '<span>' + tr('nav_cta') + '</span>';
    return;
  }
  disp.textContent = k;
  btn.innerHTML = '<span>🔑 ' + k.slice(0,12) + '...</span>';
  try{
    const r = await fetch(API + '/v1/accounts/me', {headers:{'X-Account-Key': k}});
    if(r.ok){
      const d = await r.json();
      stat.textContent = 'Tier: ' + (d.tier || 'free').toUpperCase() + (d.expiresAt ? ' · ' + d.expiresAt.slice(0,10) : '');
    }
  }catch(_){}
}

async function createInstantAccount(){
  try{
    const r = await fetch(API + '/v1/accounts/register', {
      method:'POST',
      headers:{'Content-Type':'application/json'},
      body:JSON.stringify({deviceId:'web-'+Math.random().toString(36).slice(2,10), deviceName:'Web Browser', platform:'web'})
    });
    const d = await r.json();
    if(!r.ok) throw new Error(d.error || 'Failed');
    setAcctKey(d.accountKey);
    toast('Account Key created');
  }catch(e){ toast(e.message); }
}

async function loadExistingAccount(){
  const k = document.getElementById('manualKeyInput').value.trim();
  if(!k) return toast('Enter an Account Key');
  const r = await fetch(API + '/v1/accounts/me', {headers:{'X-Account-Key': k}});
  if(!r.ok) return toast('Account key not found');
  setAcctKey(k);
  toast('Signed in');
}
function copyAcctKey(){
  const k = getAcctKey();
  if(!k) return toast('Create or sign in first');
  copyText(k);
}

function money(minor, curCode){
  const c = ((pricing && pricing.currencies) || []).find(x=>x.code === curCode);
  if(!c) return String(minor);
  const v = minor / Math.pow(10, c.decimals || 2);
  let s = v.toFixed(2);
  if(c.group) s = s.replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  return (c.symbol || '') + s + (c.suffix || '');
}
function planPrice(plan, cur){
  return (plan && plan.prices && plan.prices[cur]) || 0;
}
function periodInfo(code){
  return ((pricing && pricing.periods) || []).find(p=>p.code === code) || null;
}
function currencyMethod(cur){
  const m = ((pricing && pricing.methods) || []).find(x=>x.currency === cur);
  return (m && m.code) || '';
}
function comboWired(plan, periodCode, cur){
  const per = periodInfo(periodCode);
  return !!(plan && per && per.enabled && plan.wired && plan.wired[cur]);
}

function selectCurrency(cur){
  selectedCurrency = cur;
  renderPricing();
}

// 6 and 12 months answer "Coming Soon" at once: no estimate is ever shown.
function selectPeriod(code){
  const per = periodInfo(code);
  if(!per) return;
  if(!per.enabled){ toast(tr('coming_soon') + ' · ' + per.label); return; }
  selectedPeriod = code;
  renderPricing();
}

function selectDevices(n){
  selectedDevices = n;
  document.querySelectorAll('#devicePicker .seg-btn').forEach(b=>{
    b.classList.toggle('active', Number(b.getAttribute('data-devices')) === n);
  });
  const plans = (pricing && pricing.plans) || [];
  const pick = plans.find(p=>p.devices >= n);
  const res = document.getElementById('deviceResult');
  if(res){
    res.textContent = pick ? tr('dev_suggest').replace('{plan}', pick.name).replace('{n}', pick.devices)
                           : tr('dev_suggest_max');
  }
  document.querySelectorAll('#pricingGrid .plan-card').forEach(c=>{
    c.classList.toggle('picked', !!pick && c.getAttribute('data-plan') === pick.code);
  });
}

function renderPricing(){
  if(!pricing) return;
  const curBar = document.getElementById('currencyBar');
  if(curBar){
    curBar.innerHTML = (pricing.currencies || []).map(function(c){
      const label = c.code + (c.methodLabel ? ' · ' + c.methodLabel : '');
      return '<button class="seg-btn' + (c.code === selectedCurrency ? ' active' : '') + '" onclick="selectCurrency(\'' + c.code + '\')">' + label + '</button>';
    }).join('');
  }
  const perBar = document.getElementById('periodBar');
  if(perBar){
    perBar.innerHTML = (pricing.periods || []).map(function(p){
      return '<button class="seg-btn' + (p.code === selectedPeriod ? ' active' : '') + '" onclick="selectPeriod(\'' + p.code + '\')">' + tr('per_' + p.code) + '</button>';
    }).join('');
  }
  const picker = document.getElementById('devicePicker');
  if(picker){
    picker.innerHTML = [1,2,3,4,5,6,7,8,9,10,11].map(function(n){
      return '<button class="seg-btn' + (selectedDevices === n ? ' active' : '') + '" data-devices="' + n + '" onclick="selectDevices(' + n + ')">' + (n === 11 ? '11+' : n) + '</button>';
    }).join('');
  }
  const grid = document.getElementById('pricingGrid');
  if(!grid) return;
  const periodOn = !!(periodInfo(selectedPeriod) || {}).enabled;
  const soloPrice = planPrice((pricing.plans || []).find(p=>p.code === 'solo'), selectedCurrency);
  grid.innerHTML = (pricing.plans || []).map(function(p){
    const price = planPrice(p, selectedCurrency);
    const perDev = price > 0 ? Math.round(price / p.devices) : 0;
    let saveHtml = '<span class="plan-save empty">&nbsp;</span>';
    if(p.devices > 1 && price > 0 && soloPrice > 0){
      const pct = Math.round((1 - (price / p.devices) / soloPrice) * 100);
      if(pct > 0) saveHtml = '<span class="plan-save">' + tr('save').replace('{pct}', pct) + '</span>';
    }
    const devLabel = p.devices + ' ' + (p.devices === 1 ? tr('device_sg') : tr('device_pl'));
    const descKey = 'plan_' + p.code + '_d';
    const desc = tr(descKey) === descKey ? (p.description || '') : tr(descKey);
    return '<div class="plan-card' + (p.highlight ? ' popular' : '') + '" data-plan="' + p.code + '">' +
      (p.highlight ? '<div class="pop-badge">' + tr('best_value') + '</div>' : '') +
      '<div>' +
        '<div class="plan-title">' + p.name + '</div>' +
        '<div class="plan-devices">' + devLabel + '</div>' +
        '<div class="plan-price"><strong>' + (price > 0 ? money(price, selectedCurrency) : '—') + '</strong>' +
          (price > 0 && periodOn ? '<span>' + tr('per_month') + '</span>' : '') + '</div>' +
        '<div class="plan-per">' + (perDev > 0 ? money(perDev, selectedCurrency) + ' ' + tr('per_device') : '&nbsp;') + '</div>' +
        saveHtml +
        '<div class="plan-desc">' + desc + '</div>' +
      '</div>' +
      '<button class="' + (p.highlight ? 'btn-gold' : 'btn-outline') + '" style="width:100%" onclick="choosePlan(\'' + p.code + '\')">' +
        tr('choose_' + p.code) + '</button>' +
    '</div>';
  }).join('');
  if(selectedDevices) selectDevices(selectedDevices);
}

// A plan + period + method is orderable only when the server says it is fully wired.
// Everything else answers "Coming Soon" and creates no order.
function choosePlan(code){
  const plan = ((pricing && pricing.plans) || []).find(p=>p.code === code);
  const per = periodInfo(selectedPeriod);
  if(!per || !per.enabled){ toast(tr('coming_soon') + ' · ' + (per ? per.label : selectedPeriod)); return; }
  if(!comboWired(plan, selectedPeriod, selectedCurrency)){ toast(tr('coming_soon')); return; }
  openCheckoutModal(code);
}

function renderNodes(){
  const grid = document.getElementById('nodesGrid');
  const sel = document.getElementById('mockCountrySelect');
  const txt = document.getElementById('netSummaryText');
  if(!catalog) return;
  const nodes = catalog.nodes || [];
  document.getElementById('liveNodesBadge').textContent = '● ' + nodes.length + ' Live';
  if(nodes.length === 0){
    txt.textContent = '0 active exit nodes registered yet.';
    grid.innerHTML = '<div style="color:var(--muted);font-size:13px">No active exit nodes on api.otsi.cc yet.</div>';
    return;
  }
  txt.textContent = nodes.length + ' Live · ' + catalog.countries + ' Country · REALITY TLS 1.3';
  grid.innerHTML = nodes.map(function(n){
    return '<div class="node-chip">' +
      '<div>' +
        '<strong style="font-size:13.5px">' + n.countryCode + ' · ' + (n.city || n.countryName || n.countryCode) + '</strong>' +
        '<div style="font-size:11.5px;color:var(--muted)">' + (n.countryName || n.countryCode) + (n.latencyMs ? ' · ' + n.latencyMs + 'ms' : '') + '</div>' +
      '</div>' +
      '<span style="color:var(--ok);font-size:12px;font-weight:700">● ' + (n.status || 'Working') + '</span>' +
    '</div>';
  }).join('');
  sel.innerHTML = '<option value="AUTO">✳ Automatic (Smart)</option>' + nodes.map(function(n){
    return '<option value="' + n.countryCode + '">' + n.countryCode + ' · ' + (n.city || n.countryName || n.countryCode) + '</option>';
  }).join('');
}

function filterFaq(cat, btn){
  faqFilter = cat;
  document.querySelectorAll('#faqCats .seg-btn').forEach(b=>b.classList.remove('active'));
  if(btn) btn.classList.add('active');
  renderFaq();
}

function renderFaq(){
  const list = document.getElementById('faqList');
  const items = FAQ_DATA.filter(x => faqFilter === 'all' || x.cat === faqFilter);
  list.innerHTML = items.map(function(item, idx){
    const q = item.q[currentLang] || item.q.en;
    const a = item.a[currentLang] || item.a.en;
    return '<div class="faq-item' + (idx === 0 ? ' open' : '') + '">' +
      '<button class="faq-q" onclick="this.parentElement.classList.toggle(\'open\')">' +
        '<span>' + q + '</span><span>▾</span>' +
      '</button>' +
      '<div class="faq-a">' + a + '</div>' +
    '</div>';
  }).join('');
}

async function loadReleaseMeta(){
  try{
    const r = await fetch(API + '/apk-meta', {cache:'no-store'});
    if(!r.ok) return;
    const m = await r.json();
    const a = document.getElementById('apkDownloadBtn');
    if(a && m.apkUrl) a.href = m.apkUrl;
    const v = document.getElementById('apkVer');
    if(v && m.version && m.build) v.textContent = 'v' + m.version + ' (build ' + m.build + ')';
    const meta = document.getElementById('apkMeta');
    if(meta && m.mb) meta.textContent = m.mb + ' MB · Android APK';
  }catch(_){}
}

async function loadCatalog(notify){
  try{
    const r = await fetch(API + '/v1/public/catalog');
    if(!r.ok) return;
    catalog = await r.json();
    if(catalog.pricing) pricing = catalog.pricing;
    if(pricing && pricing.currencies && pricing.currencies.length &&
       !pricing.currencies.some(c=>c.code === selectedCurrency)){
      selectedCurrency = pricing.currencies[0].code;
    }
    if(catalog.downloads && catalog.downloads.androidApk){
      document.getElementById('apkDownloadBtn').href = catalog.downloads.androidApk;
      if(catalog.downloads.androidVer){
        document.getElementById('apkVer').textContent = catalog.downloads.androidVer;
      }
    }
    renderPricing();
    renderNodes();
    if(notify) toast('Updated');
  }catch(_){}
}

function openCheckoutModal(planCode){
  const planSel = document.getElementById('modalPlan');
  const perSel = document.getElementById('modalPeriod');
  if(pricing && planSel){
    planSel.innerHTML = pricing.plans.map(function(p){
      return '<option value="' + p.code + '">' + p.name + ' · ' + p.devices + ' ' + (p.devices === 1 ? tr('device_sg') : tr('device_pl')) + '</option>';
    }).join('');
  }
  if(pricing && perSel){
    perSel.innerHTML = pricing.periods.map(function(p){
      return '<option value="' + p.code + '"' + (p.code === selectedPeriod ? ' selected' : '') + '>' + tr('per_' + p.code) + '</option>';
    }).join('');
  }
  if(planSel && planCode) planSel.value = planCode;
  const way = currencyMethod(selectedCurrency);
  const waySel = document.getElementById('modalWay');
  if(way && waySel) waySel.value = way;
  toggleNetworkField();
  refreshAcctHeader();
  openModal('checkoutModal');
}
function toggleNetworkField(){
  const w = document.getElementById('modalWay').value;
  document.getElementById('networkField').style.display = (w === 'usdt') ? 'block' : 'none';
}

async function createOrder(){
  const plan = document.getElementById('modalPlan').value;
  const period = document.getElementById('modalPeriod').value;
  const way = document.getElementById('modalWay').value;
  const network = document.getElementById('modalNetwork').value;
  // Refuse unwired combinations before anything is created; the server refuses them too.
  const planInfo = ((pricing && pricing.plans) || []).find(p=>p.code === plan);
  const cur = {usdt:'USDT', sbp:'RUB', ngn:'NGN'}[way] || '';
  if(!comboWired(planInfo, period, cur)){
    toast(tr('coming_soon'));
    return;
  }
  let key = getAcctKey();
  if(!key){
    await createInstantAccount();
    key = getAcctKey();
    if(!key) return;
  }
  try{
    const r = await fetch(API + '/v2/orders', {
      method:'POST',
      headers:{'Content-Type':'application/json','X-Account-Key':key},
      body:JSON.stringify({plan, period, way, network})
    });
    const d = await r.json();
    if(!r.ok) throw new Error(d.message || d.error || 'Failed');
    activeOrderId = d.id;
    document.getElementById('orderBuilder').style.display = 'none';
    document.getElementById('orderPaymentBox').style.display = 'block';
    document.getElementById('ordCode').textContent = d.code || d.id;
    document.getElementById('ordStatusBadge').textContent = (d.status || 'created').toUpperCase();
    document.getElementById('ordAmount').textContent = d.amount ? (d.amount + ' ' + (d.currency || '')) : '—';
    document.getElementById('ordAmountRaw').value = d.amount || '';
    document.getElementById('ordDestValue').textContent = formatPayTo(d.payTo);
    startOrderPoll();
  }catch(e){ toast(e.message); }
}

const PAYTO_LABELS = {bybit_uid:'Bybit UID', phone:'Phone', bank:'Bank', recipient:'Recipient',
  bank_name:'Bank', account_number:'Account number', account_name:'Account name'};
function formatPayTo(p){
  if(!p) return '—';
  const lines = Object.keys(p).filter(k => p[k]).map(k => (PAYTO_LABELS[k] || k.replace(/_/g,' ')) + ': ' + p[k]);
  return lines.length ? lines.join('\n') : '—';
}

async function submitOrderClaim(){
  const key = getAcctKey();
  const note = document.getElementById('claimNote').value.trim();
  if(!activeOrderId || !key) return;
  try{
    const r = await fetch(API + '/v2/orders/' + activeOrderId + '/claim', {
      method:'POST',
      headers:{'Content-Type':'application/json','X-Account-Key':key},
      body:JSON.stringify({note: note || 'Paid via landing page'})
    });
    const d = await r.json();
    if(!r.ok) throw new Error(d.message || d.error || 'Failed');
    document.getElementById('ordStatusBadge').textContent = (d.status || 'claimed').toUpperCase();
    toast('Claim submitted');
  }catch(e){ toast(e.message); }
}

function startOrderPoll(){
  clearInterval(pollTimer);
  pollTimer = setInterval(async()=>{
    const key = getAcctKey();
    if(!activeOrderId || !key) return;
    try{
      const r = await fetch(API + '/v2/orders/' + activeOrderId, {headers:{'X-Account-Key':key}});
      if(!r.ok) return;
      const d = await r.json();
      document.getElementById('ordStatusBadge').textContent = (d.status || '').toUpperCase();
      if(d.status === 'active'){
        clearInterval(pollTimer);
        refreshAcctHeader();
        toast('Subscription ACTIVE!');
      }
    }catch(_){}
  }, 5000);
}
function resetOrderView(){
  clearInterval(pollTimer);
  document.getElementById('orderBuilder').style.display = 'block';
  document.getElementById('orderPaymentBox').style.display = 'none';
}

async function redeemQuickCode(){
  const code = document.getElementById('quickCodeInput').value.trim();
  if(!code) return toast('Enter an access or gift code');
  let key = getAcctKey();
  if(!key){
    await createInstantAccount();
    key = getAcctKey();
  }
  try{
    const r = await fetch(API + '/v2/codes/redeem', {
      method:'POST',
      headers:{'Content-Type':'application/json','X-Account-Key':key},
      body:JSON.stringify({code})
    });
    const d = await r.json();
    if(!r.ok) throw new Error(d.message || d.error || 'Invalid code');
    refreshAcctHeader();
    toast('Code redeemed');
  }catch(e){ toast(e.message); }
}

function updateMockLabels(){
  const btn = document.getElementById('mockPowerBtn');
  const lbl = document.getElementById('mockConnLabel');
  const sub = document.getElementById('mockSubLabel');
  const pill = document.getElementById('tabletStatusPill');
  btn.classList.toggle('on', mockOn);
  lbl.classList.toggle('off', !mockOn);
  lbl.textContent = mockOn ? tr('mock_connected') : tr('mock_disconnected');
  sub.textContent = mockOn ? tr('mock_sub') : tr('mock_sub_off');
  pill.textContent = mockOn ? tr('mock_connected_pill') : tr('mock_disconnected_pill');
  pill.style.color = mockOn ? 'var(--ok)' : 'var(--muted)';
  document.getElementById('mockDown').textContent = mockOn ? '128.4 Mbps' : '0.0 Mbps';
  document.getElementById('mockUp').textContent = mockOn ? '64.7 Mbps' : '0.0 Mbps';
}
function toggleMockVpn(){
  mockOn = !mockOn;
  updateMockLabels();
}

function updateGhostState(){
  const gs = document.getElementById('gs');
  const tg = document.getElementById('gsToggle');
  if(!gs || !tg) return;
  const on = tg.getAttribute('aria-checked') === 'true';
  gs.classList.toggle('off', !on);
  document.getElementById('gsState').textContent = on ? 'ON' : 'OFF';
  document.getElementById('gsHint').textContent = tr(on ? 'gs_hint_on' : 'gs_hint_off');
}
(function initGhostSplit(){
  const tg = document.getElementById('gsToggle');
  if(!tg) return;
  tg.addEventListener('click', ()=>{
    tg.setAttribute('aria-checked', tg.getAttribute('aria-checked') === 'true' ? 'false' : 'true');
    updateGhostState();
  });
  if(window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches){
    const s = document.querySelector('#gs svg');
    if(s && s.pauseAnimations) s.pauseAnimations();
  }
})();
function changeMockCountry(){
  const sel = document.getElementById('mockCountrySelect');
  document.getElementById('tabletNodeName').textContent = sel.options[sel.selectedIndex].text;
}

function drawSpark(){
  const cv = document.getElementById('sparkCanvas');
  if(!cv) return;
  const ctx = cv.getContext('2d');
  const pts = [28,36,33,54,48,68,62,84,96,79,88,92];
  ctx.clearRect(0,0,cv.width,cv.height);
  const grad = ctx.createLinearGradient(0,0,0,cv.height);
  grad.addColorStop(0,'rgba(79,216,235,0.38)');
  grad.addColorStop(1,'rgba(79,216,235,0.0)');
  ctx.beginPath();
  pts.forEach((v,i)=>{
    const x = (i/(pts.length-1))*cv.width;
    const y = cv.height - (v/110)*cv.height;
    if(i===0) ctx.moveTo(x,y); else ctx.lineTo(x,y);
  });
  ctx.strokeStyle = '#F4CD78'; ctx.lineWidth = 2.5; ctx.stroke();
  ctx.lineTo(cv.width, cv.height); ctx.lineTo(0, cv.height); ctx.closePath();
  ctx.fillStyle = grad; ctx.fill();
}

drawSpark();
renderFaq();
refreshAcctHeader();
loadReleaseMeta();
loadCatalog(false);
</script>
</body>
</html>
`
