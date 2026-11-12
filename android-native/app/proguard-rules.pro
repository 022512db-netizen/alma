-keep class org.java_websocket.** { *; }
-dontwarn org.slf4j.**
-dontwarn org.java_websocket.**
-keep class org.commonmark.** { *; }
# sherpa-onnx: its JNI reads the config classes' fields by name.
-keep class com.k2fsa.sherpa.onnx.** { *; }
# JLaTeXMath builds some macros by reflection (MacroInfo).
-keep class org.scilab.forge.jlatexmath.** { *; }
-keep class ru.noties.jlatexmath.** { *; }
-dontwarn org.scilab.forge.jlatexmath.**
