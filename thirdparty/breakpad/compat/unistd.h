#ifndef BREAKPAD_COMPAT_UNISTD_H_
#define BREAKPAD_COMPAT_UNISTD_H_

#ifdef _WIN32
#include <io.h>
#include <process.h>
#ifndef STDIN_FILENO
#define STDIN_FILENO 0
#define STDOUT_FILENO 1
#define STDERR_FILENO 2
#endif
#ifndef R_OK
#define R_OK 4
#define W_OK 2
#define X_OK 0
#define F_OK 0
#endif
#define read _read
#define write _write
#define close _close
#define lseek _lseeki64
#define access _access
#define unlink _unlink
#define getpid _getpid
#else
#include <unistd.h>
#endif

#endif
