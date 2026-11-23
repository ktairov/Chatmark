package desktop

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// Cmd+H hides the application, which does not call Window.OnHide.
func (a *app) watchApplicationHide() {
	center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(objc.RegisterName("defaultCenter"))
	name := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "NSApplicationWillHideNotification")
	queue := objc.ID(objc.GetClass("NSOperationQueue")).Send(objc.RegisterName("mainQueue"))
	callback := objc.NewBlock(func(_ objc.Block, _ objc.ID) { a.lockHiddenProtectedView() })
	observer := center.Send(objc.RegisterName("addObserverForName:object:queue:usingBlock:"), name, objc.ID(0), queue, callback)
	mygo.App.OnQuit(func() {
		center.Send(objc.RegisterName("removeObserver:"), observer)
		callback.Release()
	})
}
