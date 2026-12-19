package mesh

import (
	"context"
	"net"

	"github.com/pion/stun/v4"
)

// ServeSTUN answers STUN binding requests on pc until ctx ends, telling each
// node the address its packets arrive from: its public address behind NAT.
// Each answer leaves from the address the request was sent to (stunConn).
func ServeSTUN(ctx context.Context, pc net.PacketConn) error {
	stop := context.AfterFunc(ctx, func() { _ = pc.Close() })
	defer stop()
	conn := newSTUNConn(pc)
	buf := make([]byte, 1500)
	for {
		n, addr, dst, err := conn.read(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		ua, ok := addr.(*net.UDPAddr)
		if !ok || !stun.IsMessage(buf[:n]) {
			continue
		}
		req := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
		if err := req.Decode(); err != nil || req.Type != stun.BindingRequest {
			continue
		}
		res, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess,
			&stun.XORMappedAddress{IP: ua.IP, Port: ua.Port}, stun.Fingerprint)
		if err != nil {
			continue
		}
		_ = conn.write(res.Raw, addr, dst)
	}
}
