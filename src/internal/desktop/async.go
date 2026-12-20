package desktop

// run executes immutable work off the UI thread. Both the guard and apply run
// on the UI thread, so a result can only reach the state that still owns it.
func run[T any](a *app, guard func() bool, work func() (T, error), apply func(T, error)) {
	go func() {
		value, err := work()
		a.update(func() {
			if guard == nil || guard() {
				apply(value, err)
			}
		})
	}()
}

// withBusy serializes foreground IO and releases only its own busy state. A
// changed workspace or caller guard discards the result after releasing IO.
func withBusy[T any](a *app, guard func() bool, work func() (T, error), apply func(T, error)) {
	if a.busy() {
		return
	}
	withWorkspaceIO(a, guard, work, apply)
}

func withWorkspaceIO[T any](a *app, guard func() bool, work func() (T, error), apply func(T, error)) {
	if a.ioBusy {
		return
	}
	a.ioBusy = true
	a.ioRevision++
	revision, store := a.ioRevision, a.store
	run(a, func() bool {
		if a.ioRevision != revision {
			return false
		}
		a.ioBusy = false
		return a.store == store && (guard == nil || guard())
	}, work, apply)
}
