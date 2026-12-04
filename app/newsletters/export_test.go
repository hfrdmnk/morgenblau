package newsletters

import "context"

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
