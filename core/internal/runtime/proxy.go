package runtime

import (
	"os/exec"
	"runtime"
	"strings"
	"sync"
)

var (
	proxyOnce       sync.Once
	cachedHTTPProxy string
	cachedHTTPSProx string
	cachedNoProxy   string
)

// detectSystemProxy reads the active macOS system proxy (via `scutil --proxy`)
// once per process so CLI subprocesses inherit Clash/Surge/corporate proxies
// even when launched from a GUI app without shell proxy variables.
func detectSystemProxy() (httpProxy, httpsProxy, noProxy string) {
	proxyOnce.Do(func() {
		if runtime.GOOS != "darwin" {
			return
		}
		out, err := exec.Command("scutil", "--proxy").Output()
		if err != nil {
			return
		}
		kv := map[string]string{}
		var exceptions []string
		inExceptions := false
		for _, raw := range strings.Split(string(out), "\n") {
			line := strings.TrimSpace(raw)
			if strings.HasPrefix(line, "ExceptionsList") {
				inExceptions = true
				continue
			}
			if inExceptions {
				if line == "}" {
					inExceptions = false
					continue
				}
				if _, val, ok := strings.Cut(line, ":"); ok {
					v := strings.TrimSpace(val)
					if v != "" && v != "<local>" {
						exceptions = append(exceptions, v)
					}
				}
				continue
			}
			if k, v, ok := strings.Cut(line, ":"); ok {
				kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" && kv["HTTPPort"] != "" {
			cachedHTTPProxy = "http://" + kv["HTTPProxy"] + ":" + kv["HTTPPort"]
		}
		if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" && kv["HTTPSPort"] != "" {
			cachedHTTPSProx = "http://" + kv["HTTPSProxy"] + ":" + kv["HTTPSPort"]
		}
		if len(exceptions) > 0 {
			cachedNoProxy = strings.Join(exceptions, ",")
		}
	})
	return cachedHTTPProxy, cachedHTTPSProx, cachedNoProxy
}

// appendSystemProxy appends HTTP_PROXY / HTTPS_PROXY / NO_PROXY to env if none
// are already defined.
func appendSystemProxy(env []string) []string {
	hasHTTP, hasHTTPS, hasNoProxy := false, false, false
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		switch strings.ToUpper(k) {
		case "HTTP_PROXY":
			hasHTTP = true
		case "HTTPS_PROXY":
			hasHTTPS = true
		case "NO_PROXY":
			hasNoProxy = true
		}
	}
	httpP, httpsP, noP := detectSystemProxy()
	if !hasHTTP && httpP != "" {
		env = append(env, "HTTP_PROXY="+httpP, "http_proxy="+httpP)
	}
	if !hasHTTPS && httpsP != "" {
		env = append(env, "HTTPS_PROXY="+httpsP, "https_proxy="+httpsP)
	}
	if !hasNoProxy && noP != "" {
		env = append(env, "NO_PROXY="+noP, "no_proxy="+noP)
	}
	return env
}
