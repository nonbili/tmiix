// Starts UIKit only. The WailsAppDelegate, from the Go archive, starts the Go
// runtime once the launch has finished: starting both together can hang a cold
// launch on a device.
#import <UIKit/UIKit.h>
#include <stdio.h>
#include <time.h>

// From app_ios.go.
extern void tmiixSceneVisibility(int visible, long long at);

// Apps built with the iOS 27 SDK must adopt the scene lifecycle, which Wails
// does not. The WailsAppDelegate makes its window before any scene connects, so
// this attaches that window to the scene, and passes the scene's lifecycle on
// to the app delegate, which no longer receives it from UIKit.
@interface TmiixSceneDelegate : UIResponder <UIWindowSceneDelegate>
@property (strong, nonatomic) UIWindow *window;
@end

@implementation TmiixSceneDelegate

- (id<UIApplicationDelegate>)appDelegate {
    return UIApplication.sharedApplication.delegate;
}

- (void)scene:(UIScene *)scene willConnectToSession:(UISceneSession *)session options:(UISceneConnectionOptions *)options {
    if (![scene isKindOfClass:[UIWindowScene class]]) return;
    UIWindowScene *windowScene = (UIWindowScene *)scene;
    UIWindow *window = [self.appDelegate respondsToSelector:@selector(window)] ? self.appDelegate.window : nil;
    if (window == nil) {
        window = [[UIWindow alloc] initWithWindowScene:windowScene];
        window.rootViewController = [[UIViewController alloc] init];
        // Wails puts its WebView in the app delegate's window.
        if ([self.appDelegate respondsToSelector:@selector(setWindow:)]) self.appDelegate.window = window;
    } else {
        window.windowScene = windowScene;
        window.frame = windowScene.coordinateSpace.bounds;
    }
    self.window = window;
    [window makeKeyAndVisible];
}

- (void)forward:(SEL)selector {
    id<UIApplicationDelegate> delegate = self.appDelegate;
    if ([delegate respondsToSelector:selector]) {
        ((void (*)(id, SEL, UIApplication *))[(NSObject *)delegate methodForSelector:selector])(delegate, selector, UIApplication.sharedApplication);
    }
}

- (void)sceneDidBecomeActive:(UIScene *)scene { [self forward:@selector(applicationDidBecomeActive:)]; }
- (void)sceneWillResignActive:(UIScene *)scene { [self forward:@selector(applicationWillResignActive:)]; }
- (void)sceneWillEnterForeground:(UIScene *)scene {
    tmiixSceneVisibility(1, (long long)clock_gettime_nsec_np(CLOCK_MONOTONIC));
    [self forward:@selector(applicationWillEnterForeground:)];
}
- (void)sceneDidEnterBackground:(UIScene *)scene {
    tmiixSceneVisibility(0, (long long)clock_gettime_nsec_np(CLOCK_MONOTONIC));
    [self forward:@selector(applicationDidEnterBackground:)];
}

@end

// Keeps private keys out of device backups. The path is sshDirectory in
// platform_paths_mobile.go.
static void excludeKeysFromBackup(void) {
    NSFileManager *files = NSFileManager.defaultManager;
    NSURL *support = [files URLsForDirectory:NSApplicationSupportDirectory inDomains:NSUserDomainMask].firstObject;
    NSURL *keys = [support URLByAppendingPathComponent:@"ssh" isDirectory:YES];
    NSError *error = nil;
    if (![files createDirectoryAtURL:keys withIntermediateDirectories:YES
                          attributes:@{NSFilePosixPermissions: @0700} error:&error] ||
        ![keys setResourceValue:@YES forKey:NSURLIsExcludedFromBackupKey error:&error]) {
        NSLog(@"could not exclude SSH keys from backups: %@", error);
    }
}

int main(int argc, char *argv[]) {
    @autoreleasepool {
        excludeKeysFromBackup();
        setvbuf(stdout, NULL, _IONBF, 0);
        setvbuf(stderr, NULL, _IONBF, 0);
        return UIApplicationMain(argc, argv, nil, @"WailsAppDelegate");
    }
}
