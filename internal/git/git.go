// Package git asks the git command about a folder.
package git

import "os/exec"

// Output runs git in dir and returns what it printed, or nothing if git can't answer.
func Output(dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}
