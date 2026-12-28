/* Isolate WebKitGTK page loading from Wails. No workspace or network access. */
#include <gtk/gtk.h>
#include <webkit/webkit.h>

static gboolean loaded = FALSE;

static void on_load(WebKitWebView *view, WebKitLoadEvent event, gpointer data) {
    if (event == WEBKIT_LOAD_FINISHED) {
        loaded = TRUE;
        g_print("native-webkit-load-finished\n");
    }
}

static gboolean deadline(gpointer app) {
    g_application_quit(app);
    return G_SOURCE_REMOVE;
}

static void activate(GtkApplication *app) {
    GtkWidget *window = gtk_application_window_new(app);
    GtkWidget *view = webkit_web_view_new();
    g_signal_connect(view, "load-changed", G_CALLBACK(on_load), NULL);
    gtk_window_set_title(GTK_WINDOW(window), "Docket native WebKit probe");
    gtk_window_set_default_size(GTK_WINDOW(window), 480, 300);
    gtk_window_set_child(GTK_WINDOW(window), view);
    gtk_window_present(GTK_WINDOW(window));
    webkit_web_view_load_html(WEBKIT_WEB_VIEW(view), "<h1>Native WebKit loaded</h1>", NULL);
    g_timeout_add_seconds(8, deadline, app);
}

int main(int argc, char **argv) {
    GtkApplication *app = gtk_application_new("org.docket.WebKitProbe", G_APPLICATION_NON_UNIQUE);
    g_signal_connect(app, "activate", G_CALLBACK(activate), NULL);
    int status = g_application_run(G_APPLICATION(app), argc, argv);
    g_object_unref(app);
    if (status != 0) return status;
    if (!loaded) {
        g_printerr("Native WebKit did not report a completed load\n");
        return 1;
    }
    return 0;
}
