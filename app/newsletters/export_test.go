package newsletters

import "context"

func UseLocalParts(parts ...string) func() {
	previous := newLocalPart
	next := 0
	newLocalPart = func() (string, error) {
		part := parts[min(next, len(parts)-1)]
		next++
		return part, nil
	}
	return func() { newLocalPart = previous }
}

func Deliver(ctx context.Context, envelopeFrom string, raw []byte, addresses ...string) error {
	var found []recipient
	for _, address := range addresses {
		r, err := recipientFor(ctx, address)
		if err != nil {
			return err
		}
		found = append(found, r)
	}
	return acceptReceipts(ctx, envelopeFrom, found, raw)
}

var ReceiptBackoff = receiptBackoff
