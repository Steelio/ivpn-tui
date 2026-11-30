// probe: read-only smoke test against the live daemon. Prints message names and
// sizes only (payloads can contain account/session secrets).
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/ivpn/desktop-app/daemon/protocol/ivpnclient"
	"github.com/ivpn/desktop-app/daemon/protocol/types"
)

func main() {
	c, err := ivpnclient.NewClient(nil, nil, 10*time.Second,
		ivpnclient.ClientInfo{Type: ivpnclient.ClientCli, Name: "ivpn-tui-probe", Version: "0.0.1"})
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if err := c.Connect(3 * time.Second); err != nil {
		fmt.Println("connect:", err)
		os.Exit(1)
	}
	defer c.Disconnect()
	c.SetMessageEventHandler("", func(name, data string) {
		fmt.Printf("event %-28s %6d bytes\n", name, len(data))
	})
	hello := c.InitHelloRequest()
	hello.GetServersList = true
	hello.GetSplitTunnelStatus = true
	var resp types.HelloResp
	if err := c.SendRecv(&hello, &resp); err != nil {
		fmt.Println("hello:", err)
		os.Exit(1)
	}
	fmt.Printf("hello ok: daemon %s, logged-in=%v\n", resp.Version, resp.Session.AccountID != "")
	time.Sleep(2 * time.Second)
}
