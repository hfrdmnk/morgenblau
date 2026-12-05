package newsletters_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"app/newsletters"
)

func TestTagLimitsMatchTheSubscriptionAndSaveLexicons(t *testing.T) {
	for _, record := range []string{"subscription", "save"} {
		raw, err := os.ReadFile(filepath.Join("..", "lexicons", "blue", "morgen", "feed", record+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var lexicon struct {
			Defs struct {
				Main struct {
					Record struct {
						Properties struct {
							Tags struct {
								MaxLength int `json:"maxLength"`
								Items     struct {
									MaxGraphemes int `json:"maxGraphemes"`
								} `json:"items"`
							} `json:"tags"`
						} `json:"properties"`
					} `json:"record"`
				} `json:"main"`
			} `json:"defs"`
		}
		if err := json.Unmarshal(raw, &lexicon); err != nil {
			t.Fatal(err)
		}
		tags := lexicon.Defs.Main.Record.Properties.Tags
		if tags.MaxLength != newsletters.MaxSaveTags || tags.Items.MaxGraphemes != newsletters.MaxTagLength {
			t.Errorf("%s tags allow %d of %d graphemes, newsletters allow %d of %d: newsletter sources and saves take the same tags as feed subscriptions and URL saves", record, tags.MaxLength, tags.Items.MaxGraphemes, newsletters.MaxSaveTags, newsletters.MaxTagLength)
		}
	}
}
