{
    "targets": [
        {
            "target_name": "alma_notifications",
            "conditions": [
                ["OS==\"mac\"", {
                    "sources": ["src/addon.mm"],
                    "defines": ["NAPI_VERSION=8"],
                    "include_dirs": [
                        "<!@(node -p \"require('node-addon-api').include_dir\")"
                    ],
                    "cflags!": ["-fno-exceptions"],
                    "cflags_cc!": ["-fno-exceptions"],
                    "xcode_settings": {
                        "GCC_ENABLE_CPP_EXCEPTIONS": "YES",
                        "CLANG_ENABLE_OBJC_ARC": "YES",
                        "CLANG_CXX_LIBRARY": "libc++",
                        "MACOSX_DEPLOYMENT_TARGET": "11.0",
                        "OTHER_CPLUSPLUSFLAGS": ["-std=c++17", "-stdlib=libc++"],
                        "OTHER_LDFLAGS": ["-framework", "Cocoa", "-framework", "WebKit", "-framework", "QuartzCore"]
                    }
                }],
                ["OS!=\"mac\"", {
                    "type": "none"
                }]
            ]
        }
    ]
}
