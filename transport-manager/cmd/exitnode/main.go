package main

import (
	"bytes"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
)

const exitConfig = `{
  "log": { "loglevel": "warning" },
  "inbounds": [
    {
      "tag": "vless-in",
      "listen": "0.0.0.0",
      "port": 14430,
      "protocol": "vless",
      "settings": {
        "clients": [
          { "id": "11111111-1111-4111-8111-111111111111" }
        ],
        "decryption": "none"
      },
      "streamSettings": {
        "network": "tcp",
        "security": "none"
      }
    }
  ],
  "outbounds": [
    { "tag": "direct", "protocol": "freedom" }
  ]
}`

func main() {
	cfg, err := core.LoadConfig("json", bytes.NewReader([]byte(exitConfig)))
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	inst, err := core.New(cfg)
	if err != nil {
		log.Fatalf("xray init failed: %v", err)
	}
	if err := inst.Start(); err != nil {
		log.Fatalf("xray start failed: %v", err)
	}
	defer inst.Close()
	log.Println("NEVERDARK Xray VLESS exit node listening on 0.0.0.0:14430")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
}
