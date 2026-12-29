package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"sync"
)

func main() {
	type state struct {
		On          bool `json:"on"`
		Mode        int  `json:"mode"`
		Temperature int  `json:"temperature"`
		Writes      int  `json:"writes"`
		Freeze      bool `json:"freeze"`
	}
	st := state{Mode: 0x43, Temperature: 24}
	var mu sync.Mutex
	http.HandleFunc("/fixture-state", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		json.NewEncoder(w).Encode(st)
	})
	http.HandleFunc("/freeze", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		mu.Lock()
		st.Freeze = true
		mu.Unlock()
		w.Write([]byte("ok"))
	})
	go func() { log.Fatal(http.ListenAndServe("127.0.0.1:8080", nil)) }()
	c, e := net.ListenUDP("udp4", &net.UDPAddr{Port: 3610})
	if e != nil {
		log.Fatal(e)
	}
	defer c.Close()
	for {
		b := make([]byte, 512)
		n, from, e := c.ReadFromUDP(b)
		if e != nil {
			log.Fatal(e)
		}
		r := b[:n]
		if n < 12 || !bytes.Equal(r[:2], []byte{0x10, 0x81}) || !bytes.Equal(r[4:10], []byte{5, 255, 1, 1, 0x30, 1}) {
			continue
		}
		mu.Lock()
		props := map[byte]byte{0x80: 0x31, 0xb0: byte(st.Mode), 0xb3: byte(st.Temperature), 0xbb: 21}
		if st.On {
			props[0x80] = 0x30
		}
		code := byte(0x72)
		body := []byte{}
		switch {
		case r[10] == 0x62 && bytes.Equal(r[11:], []byte{4, 0x80, 0, 0xb0, 0, 0xb3, 0, 0xbb, 0}):
			body = []byte{4, 0x80, 1, props[0x80], 0xb0, 1, props[0xb0], 0xb3, 1, props[0xb3], 0xbb, 1, props[0xbb]}
		case r[10] == 0x62 && n == 14 && r[11] == 1 && r[13] == 0:
			p := r[12]
			if p == 0x9e || p == 0x9f {
				body = []byte{1, p, 4, 3, 0x80, 0xb0, 0xb3}
			} else if v, ok := props[p]; ok {
				body = []byte{1, p, 1, v}
			}
		case r[10] == 0x61 && n == 15 && r[11] == 1 && r[13] == 1:
			p, v := r[12], r[14]
			valid := p == 0x80 && (v == 0x30 || v == 0x31) || p == 0xb0 && (v == 0x42 || v == 0x43) || p == 0xb3 && v >= 18 && v <= 30
			if valid {
				st.Writes++
				if !st.Freeze {
					switch p {
					case 0x80:
						st.On = v == 0x30
					case 0xb0:
						st.Mode = int(v)
					case 0xb3:
						st.Temperature = int(v)
					}
				}
				code = 0x71
				body = []byte{1, p, 0}
			}
		}
		mu.Unlock()
		if len(body) == 0 {
			continue
		}
		out := append([]byte{0x10, 0x81, r[2], r[3], 1, 0x30, 1, 5, 255, 1, code}, body...)
		from.Port = 3610
		c.WriteToUDP(out, from)
	}
}
