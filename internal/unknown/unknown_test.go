package unknown_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jordanbyron/agent-inbox/internal/unknown"
)

type inner struct {
	Depth int `json:"depth"`
}

type sample struct {
	inner
	Name    string `json:"name,omitempty"`
	Plain   int
	Skipped string `json:"-"`
}

func TestRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		in   string
		rest unknown.Fields
		out  string
	}{
		{
			name: "only known members",
			in:   `{"depth":1,"name":"n","Plain":2}`,
			out:  `{"depth":1,"name":"n","Plain":2}`,
		},
		{
			name: "unknown members kept as written, after the known ones",
			in:   `{"ratio":1.50,"depth":1,"name":"n","list":[1,{"a":null}],"Plain":2}`,
			rest: unknown.Fields{"ratio": []byte(`1.50`), "list": []byte(`[1,{"a":null}]`)},
			out:  `{"depth":1,"name":"n","Plain":2,"list":[1,{"a":null}],"ratio":1.50}`,
		},
		{
			name: "a member named for a skipped field is unknown",
			in:   `{"depth":0,"Plain":0,"Skipped":"s","-":1}`,
			rest: unknown.Fields{"Skipped": []byte(`"s"`), "-": []byte(`1`)},
			out:  `{"depth":0,"Plain":0,"-":1,"Skipped":"s"}`,
		},
		{
			name: "a known member left out when empty",
			in:   `{"depth":0,"Plain":0,"name":"","extra":true}`,
			rest: unknown.Fields{"extra": []byte(`true`)},
			out:  `{"depth":0,"Plain":0,"extra":true}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var v sample
			rest, err := unknown.Unmarshal([]byte(tc.in), &v)
			require.NoError(t, err)
			require.Equal(t, tc.rest, rest)

			out, err := unknown.Marshal(v, rest)
			require.NoError(t, err)
			require.Equal(t, tc.out, string(out))
		})
	}
}

func TestMarshalAddsToAnEmptyObject(t *testing.T) {
	out, err := unknown.Marshal(struct{}{}, unknown.Fields{"a": []byte(`1`)})
	require.NoError(t, err)
	require.Equal(t, `{"a":1}`, string(out))
}

func TestUnmarshalRejectsANonObject(t *testing.T) {
	var v sample
	_, err := unknown.Unmarshal([]byte(`[1]`), &v)
	require.Error(t, err)
}
