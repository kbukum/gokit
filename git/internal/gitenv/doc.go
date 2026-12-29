// Package gitenv names the environment variables that bind git to a particular repository.
//
// Git exports them to hooks, and they override the repository found from the working directory,
// so a subprocess aimed at an explicit directory must not inherit them.
package gitenv
