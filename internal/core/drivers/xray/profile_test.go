package xray

import (
 "strings"
 "testing"
 "veyra/internal/parser"
)
func TestBuildXHTTPRealityProfilePreservesTransport(t *testing.T){
 p,e:=parser.ParseLink("vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443?type=xhttp&security=reality&sni=example.com&fp=chrome&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=abcd&spx=%2Fspider&path=%2Ffixture&host=fixture.invalid&mode=packet-up&encryption=none#fixture")
 if e!=nil{t.Fatal(e)}
 raw,e:=BuildXHTTPProfile(*p);if e!=nil{t.Fatal(e)}
 for _,s:=range []string{`"network":"xhttp"`,`"mode":"packet-up"`,`"path":"/fixture"`,`"host":"fixture.invalid"`,`"security":"reality"`,`"spiderX":"/spider"`,`"shortId":"abcd"`}{if !strings.Contains(string(raw),s){t.Fatalf("missing native transport field %s",s)}}
 if _,e=Prepare(raw,2080,2081,"");e!=nil{t.Fatal(e)}
}
func TestXHTTPRejectsUnsafeUnsupportedExtensions(t *testing.T){
 for _,extra:=range []string{"&extra=%7B%22downloadSettings%22%3A%7B%7D%7D","&allowInsecure=1","&unrecognized=1","&encryption=other"}{
  p,e:=parser.ParseLink("vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443?type=xhttp&security=tls&path=%2Ffixture"+extra)
  if e!=nil{t.Fatal(e)}
  if _,e=BuildXHTTPProfile(*p);e==nil{t.Fatal("unsupported XHTTP config accepted")}
 }
}

func TestRejectPlainXHTTPProfile(t *testing.T){
 p,e:=parser.ParseLink("vless://11111111-1111-1111-1111-111111111111@127.0.0.1:443?type=xhttp&security=none&path=%2Ffixture")
 if e!=nil{t.Fatal(e)}
 if _,e=BuildXHTTPProfile(*p);e==nil{t.Fatal("unauthenticated plaintext XHTTP was accepted")}
}
