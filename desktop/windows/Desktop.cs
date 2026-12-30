using System;
using System.IO;
using System.Drawing;
using System.Windows.Forms;
using System.Threading.Tasks;
using System.Reflection;

using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;
using System.Runtime.InteropServices;
[assembly:System.Runtime.Versioning.TargetFramework(".NETFramework,Version=v4.8")]
[assembly:AssemblyVersion("1.1.3.0")]
[assembly:AssemblyProduct("MyCloud Desktop")]
[assembly:AssemblyTitle("MyCloud Desktop")]
public sealed class Desktop : Form {
 readonly string folder=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"MyCloud","Drive");
 readonly WebView2 view=new WebView2{Dock=DockStyle.Fill,AllowExternalDrop=true};
 readonly TableLayoutPanel shell=new TableLayoutPanel{Dock=DockStyle.Fill,ColumnCount=1,RowCount=2,Margin=Padding.Empty,Padding=Padding.Empty};
 readonly ToolStrip bar=new ToolStrip{Dock=DockStyle.Fill,Margin=Padding.Empty,GripStyle=ToolStripGripStyle.Hidden,AutoSize=false,Height=40,Padding=new Padding(12,4,12,4),BackColor=Color.FromArgb(248,250,253),ForeColor=Color.FromArgb(52,68,92)};
 readonly Panel connect=new Panel{Dock=DockStyle.Fill,BackColor=Color.FromArgb(241,246,255)};
 readonly TextBox url=new TextBox();
 readonly Label hint=new Label();
 readonly Button submit=new Button();
 ToolStripButton back,forward,downloads;
 CoreWebView2 core;
 Uri origin;
 int active;
 bool selfTest;
 bool uploading;
 bool ready;
 string ServerFile{get{return Path.Combine(folder,"server.txt");}}
 [DllImport("user32.dll")] static extern IntPtr GetWindowDpiAwarenessContext(IntPtr hwnd);
 [DllImport("user32.dll")] static extern bool AreDpiAwarenessContextsEqual(IntPtr a,IntPtr b);
 [STAThread] public static int Main(){
 Application.EnableVisualStyles();Application.SetCompatibleTextRenderingDefault(false);
 using(var window=new Desktop()){
 if(Array.IndexOf(Environment.GetCommandLineArgs(),"--self-test")>=0){
 if(!AreDpiAwarenessContextsEqual(GetWindowDpiAwarenessContext(window.Handle),new IntPtr(-4)))return 2;
 window.selfTest=true;window.Opacity=0;window.ShowInTaskbar=false;window.Show();
 window.connect.Visible=false;window.bar.Visible=true;window.view.Visible=true;
 foreach(int width in new[]{850,1280,2048}){
 window.ClientSize=new Size(width,700);
 foreach(int height in new[]{40,50,60,80}){
 window.shell.RowStyles[0].Height=height;window.shell.PerformLayout();
 if(window.bar.Bottom!=window.view.Top||window.view.Top!=height||window.view.Bottom!=window.shell.ClientSize.Height)return 3;
 }
 }
 foreach(bool night in new[]{true,false,true}){
 window.ApplyTheme(night);
 if((window.bar.BackColor.GetBrightness()<0.5f)!=night||window.menu.DropDown.BackColor!=window.bar.BackColor||window.downloads.ForeColor!=window.bar.ForeColor)return 4;
 }
 Uri u;return window.connect.Controls.Count==1&&window.bar.Items.Count>=8&&Valid("http://127.0.0.1:8080",out u)&&Valid("https://drive.example.com",out u)&&!Valid("http://remote.example.com",out u)&&!Valid("file:///drive",out u)&&Ticket(new Uri("https://node.test/files/f/content?token=test"))?0:1;
 }
 Application.Run(window);}
 return Environment.ExitCode;
 }
 bool dark;
 ToolStripDropDownButton menu;
 [DllImport("dwmapi.dll")]
 static extern int DwmSetWindowAttribute(IntPtr hwnd,int attribute,ref int value,int size);
 void ApplyTheme(bool night){
 dark=night;
 int enabled=night?1:0;
 if(DwmSetWindowAttribute(Handle,20,ref enabled,4)!=0)DwmSetWindowAttribute(Handle,19,ref enabled,4);
 var bg=night?Color.FromArgb(15,23,42):Color.FromArgb(248,250,253);
 var fg=night?Color.FromArgb(226,232,240):Color.FromArgb(52,68,92);
 int caption=night?ColorTranslator.ToWin32(bg):-1;
 DwmSetWindowAttribute(Handle,35,ref caption,4);
 var renderer=new ThemeRenderer(night);
 bar.Renderer=renderer;bar.BackColor=bg;bar.ForeColor=fg;
 foreach(ToolStripItem item in bar.Items)item.ForeColor=fg;
 menu.DropDown.Renderer=renderer;menu.DropDown.BackColor=bg;
 foreach(ToolStripItem item in menu.DropDownItems){item.ForeColor=fg;item.BackColor=bg;}
 connect.BackColor=night?Color.FromArgb(2,6,23):Color.FromArgb(241,246,255);
 var card=connect.Controls[0];card.BackColor=night?bg:Color.White;card.ForeColor=fg;
 card.Controls[0].ForeColor=night?Color.LightSkyBlue:Color.FromArgb(29,82,199);
 url.BackColor=night?Color.FromArgb(30,41,59):Color.White;url.ForeColor=fg;
 bar.Invalidate(true);
 }
 sealed class ThemeRenderer:ToolStripSystemRenderer{
 readonly bool night;
 public ThemeRenderer(bool value){night=value;}
 protected override void OnRenderArrow(ToolStripArrowRenderEventArgs e){e.ArrowColor=e.Item.ForeColor;base.OnRenderArrow(e);}
 protected override void OnRenderSeparator(ToolStripSeparatorRenderEventArgs e){
 int x=e.Item.Width/2;
 using(var p=new Pen(night?Color.FromArgb(51,65,85):Color.FromArgb(218,226,237)))e.Graphics.DrawLine(p,x,6,x,e.Item.Height-6);
 }
 protected override void OnRenderDropDownButtonBackground(ToolStripItemRenderEventArgs e){OnRenderButtonBackground(e);}
 protected override void OnRenderMenuItemBackground(ToolStripItemRenderEventArgs e){OnRenderButtonBackground(e);}
 protected override void OnRenderImageMargin(ToolStripRenderEventArgs e){}

 protected override void OnRenderToolStripBackground(ToolStripRenderEventArgs e){
 e.Graphics.Clear(e.ToolStrip.BackColor);
 }
 protected override void OnRenderToolStripBorder(ToolStripRenderEventArgs e){
 using(var pen=new Pen(night?Color.FromArgb(30,41,59):Color.FromArgb(218,226,237)))e.Graphics.DrawLine(pen,0,e.ToolStrip.Height-1,e.ToolStrip.Width,e.ToolStrip.Height-1);
 }
 protected override void OnRenderButtonBackground(ToolStripItemRenderEventArgs e){
 if(e.Item.Selected||e.Item.Pressed){
 using(var brush=new SolidBrush(night?Color.FromArgb(43,60,85):Color.FromArgb(225,236,253)))e.Graphics.FillRectangle(brush,new Rectangle(Point.Empty,e.Item.Size));
 }
 }
 }
 ToolStripButton Tool(string label,string tip,EventHandler click,bool right=false){
 var item=new ToolStripButton(label,null,click){ForeColor=bar.ForeColor,AccessibleName=tip,Padding=new Padding(6,0,6,0),Alignment=right?ToolStripItemAlignment.Right:ToolStripItemAlignment.Left};
 item.MouseEnter+=delegate{item.ForeColor=dark?Color.LightSkyBlue:Color.FromArgb(31,67,125);};
 item.MouseLeave+=delegate{item.ForeColor=bar.ForeColor;};
 bar.Items.Add(item);return item;
 }
 Desktop(){
 SuspendLayout();
 Text="MyCloud Desktop";Font=new Font("Microsoft JhengHei UI",10);StartPosition=FormStartPosition.CenterScreen;
 AutoScaleDimensions=new SizeF(96,96);AutoScaleMode=AutoScaleMode.Dpi;
 ClientSize=new Size(1280,820);MinimumSize=new Size(850,560);

 shell.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));
 shell.RowStyles.Add(new RowStyle(SizeType.Absolute,40));
 shell.RowStyles.Add(new RowStyle(SizeType.Percent,100));
 view.Margin=Padding.Empty;
 shell.Controls.Add(bar,0,0);
 shell.Controls.Add(view,0,1);
 Controls.Add(shell);Controls.Add(connect);connect.BringToFront();
 var card=new Panel{Size=new Size(510,344),BackColor=Color.White};
 connect.Controls.Add(card);
 connect.Resize+=delegate{card.Left=(connect.Width-card.Width)/2;card.Top=(connect.Height-card.Height)/2;};
 card.Controls.Add(new Label{Text="MyCloud",Font=new Font("Segoe UI",23,FontStyle.Bold),ForeColor=Color.FromArgb(29,82,199),Bounds=new Rectangle(34,26,440,52)});
 card.Controls.Add(new Label{Text="連接伺服器，直接開啟你的雲端硬碟。",Bounds=new Rectangle(36,85,440,32)});
 card.Controls.Add(new Label{Text="MyCloud 伺服器網址",Bounds=new Rectangle(36,136,440,24)});
 url.Bounds=new Rectangle(36,162,438,32);url.Font=new Font("Segoe UI",12);url.Text="http://127.0.0.1:8080";card.Controls.Add(url);
 hint.Bounds=new Rectangle(36,203,440,54);card.Controls.Add(hint);
 submit.Text="開啟 MyCloud";submit.Bounds=new Rectangle(36,266,438,45);submit.BackColor=Color.FromArgb(37,99,235);submit.ForeColor=Color.White;submit.FlatStyle=FlatStyle.Flat;submit.FlatAppearance.BorderSize=0;
 submit.Click+=delegate{Open();};card.Controls.Add(submit);AcceptButton=submit;
 bar.Font=new Font("Microsoft JhengHei UI",9);bar.Renderer=new ThemeRenderer(false);

 back=Tool("←","上一頁",delegate{if(core.CanGoBack)core.GoBack();});
 forward=Tool("→","下一頁",delegate{if(core.CanGoForward)core.GoForward();});
 Tool("↻","重新載入此頁",delegate{if(ConfirmTransfer())core.Reload();});
 foreach(ToolStripItem i in bar.Items)i.Font=new Font("Segoe UI Symbol",12);
 bar.Items.Add(new ToolStripSeparator());
 Tool("我的硬碟","開啟硬碟列表",delegate{Go("/drives");});
 Tool("傳輸中心","查看傳輸工作",delegate{Go("/transfers");});
 menu=new ToolStripDropDownButton("更多"){ForeColor=bar.ForeColor,Alignment=ToolStripItemAlignment.Right,Padding=new Padding(6,0,6,0)};bar.Items.Add(menu);
 menu.DropDownItems.Add("切換伺服器",null,delegate{if(ConfirmTransfer())ShowServer("");});
 menu.DropDownItems.Add("設定下載位置",null,delegate{
 using(var d=new FolderBrowserDialog{Description="選擇下載資料夾",SelectedPath=core.Profile.DefaultDownloadFolderPath}){
 if(d.ShowDialog(this)==DialogResult.OK){try{core.Profile.DefaultDownloadFolderPath=d.SelectedPath;}catch(Exception ex){MessageBox.Show(this,ex.Message);}}
 }});
 downloads=Tool("下載清單","開啟或隱藏下載清單",delegate{if(core.IsDefaultDownloadDialogOpen)core.CloseDefaultDownloadDialog();else core.OpenDefaultDownloadDialog();},true);
 ShowServer("");
 ResumeLayout(true);
 Load+=delegate{FitDisplay();};
 DpiChanged+=delegate{BeginInvoke(new Action(FitDisplay));};
 Shown+=async delegate{if(!selfTest)await Start();};
 FormClosing+=delegate(object sender,FormClosingEventArgs e){if(!ConfirmTransfer())e.Cancel=true;};
 }
 void FitDisplay(){
 if(IsDisposed)return;
 var area=Screen.FromControl(this).WorkingArea;
 float scale=DeviceDpi/96f;
 MinimumSize=new Size(Math.Min(area.Width,(int)Math.Round(850*scale)),Math.Min(area.Height,(int)Math.Round(560*scale)));
 if(WindowState==FormWindowState.Normal)Size=new Size(Math.Min(Width,area.Width),Math.Min(Height,area.Height));
 shell.RowStyles[0].Height=(int)Math.Round(40*scale);
 shell.PerformLayout();
 var card=connect.Controls[0];
 card.Location=new Point(Math.Max(0,(connect.ClientSize.Width-card.Width)/2),Math.Max(0,(connect.ClientSize.Height-card.Height)/2));
 view.PerformLayout();
 }
 bool ConfirmTransfer(){return (!uploading&&active==0)||MessageBox.Show(this,"尚有傳輸進行中，離開可能中斷傳輸。確定繼續？","MyCloud",MessageBoxButtons.OKCancel,MessageBoxIcon.Warning)==DialogResult.OK;}
 void ShowServer(string error){
 bar.Visible=false;connect.Visible=true;view.Visible=false;AcceptButton=submit;
 hint.ForeColor=error==""?(dark?Color.LightSteelBlue:Color.SlateGray):(dark?Color.LightSalmon:Color.Firebrick);
 hint.Text=error==""?"遠端請使用 HTTPS。本機可使用 http://127.0.0.1:8080。":error;
 submit.Enabled=ready;url.Focus();url.SelectAll();
 }
 static bool Valid(string text,out Uri u){
 return Uri.TryCreate(text,UriKind.Absolute,out u)&&u.UserInfo==""&&u.Query==""&&u.Fragment==""&&u.AbsolutePath=="/"&&(u.Scheme=="https"||u.Scheme=="http"&&u.IsLoopback);
 }
 bool Ticket(Uri u){
 bool httpsOnly=origin==null||origin.Scheme=="https";
 bool schemeOk=u.Scheme=="https"||(!httpsOnly&&u.Scheme=="http"&&u.IsLoopback);
 return schemeOk&&u.UserInfo==""&&u.Query.Contains("token=")&&
 ((u.AbsolutePath.Contains("/files/")&&u.AbsolutePath.EndsWith("/content"))||(u.AbsolutePath.Contains("/archives/")&&u.AbsolutePath.EndsWith("/download")));
 }
 bool Same(Uri uri){return origin!=null&&uri.GetLeftPart(UriPartial.Authority)==origin.GetLeftPart(UriPartial.Authority);}
 void Open(){
 Uri u;if(!ready)return;
 if(!Valid(url.Text.Trim(),out u)){ShowServer("請輸入完整的 HTTPS 伺服器根網址，勿包含登入頁路徑或參數。");return;}
 origin=u;
 Text="MyCloud Desktop   ·   "+u.Authority;
 AcceptButton=null;connect.Visible=false;bar.Visible=true;view.Visible=true;view.Focus();
 uploading=false;core.Navigate(new Uri(origin,"/drives").AbsoluteUri);
 }
 async void Go(string path){
 if(!ready||origin==null)return;
 try{
 // Only the two constant toolbar paths may be sent to the page.
 if(path!="/drives"&&path!="/transfers")return;
 Uri source;
 if(Uri.TryCreate(core.Source,UriKind.Absolute,out source)&&Same(source)){
 var handled=await core.ExecuteScriptAsync("!window.dispatchEvent(new CustomEvent('mycloud:navigate',{cancelable:true,detail:'"+path+"'}))");
 if(handled=="true")return;
 }
 if(ConfirmTransfer())core.Navigate(new Uri(origin,path).AbsoluteUri);
 }catch(InvalidOperationException){ShowServer("請重新開啟 MyCloud。");}
 }
 async Task Start(){
 try{
#if TEST
 string root=Path.Combine(Path.GetTempPath(),"MyCloud-Test-"+Guid.NewGuid().ToString("N"));
 var environment=await CoreWebView2Environment.CreateAsync(null,root);
#else
 Directory.CreateDirectory(folder);
 var environment=await CoreWebView2Environment.CreateAsync(null,Path.Combine(folder,"WebView2"));
#endif
 view.Visible=true;connect.BringToFront();await view.EnsureCoreWebView2Async(environment);
 core=view.CoreWebView2;
 core.Settings.AreHostObjectsAllowed=false;core.Settings.IsWebMessageEnabled=true;
 core.Settings.UserAgent=core.Settings.UserAgent+" MyCloudDesktop/1.1.3";
 core.WebMessageReceived+=(s,e)=>{
 Uri from;if(!Uri.TryCreate(e.Source,UriKind.Absolute,out from)||!Same(from))return;
 if(e.WebMessageAsJson=="1"||e.WebMessageAsJson=="0"){ApplyTheme(e.WebMessageAsJson=="1");return;}
 if(e.WebMessageAsJson=="true")uploading=true;else if(e.WebMessageAsJson=="false")uploading=false;
 };
 await core.AddScriptToExecuteOnDocumentCreatedAsync(@"
 (function(){
   if(window!==window.top)return;
   function start(){
    const root=document.documentElement;
    let last;
    function sync(){
      const value=root.classList.contains('dark')?1:0;
      if(value!==last){window.chrome.webview.postMessage(value);last=value;}
    }
    new MutationObserver(sync).observe(root,{attributes:true,attributeFilter:['class']});
    sync();
   }
   if(document.documentElement)start();else document.addEventListener('DOMContentLoaded',start,{once:true});
 })();");
 core.ProcessFailed+=(s,e)=>{
 if(e.ProcessFailedKind==CoreWebView2ProcessFailedKind.BrowserProcessExited||e.ProcessFailedKind==CoreWebView2ProcessFailedKind.RenderProcessExited){
 ready=false;ShowServer("WebView2 顯示程序已停止。請關閉應用程式並重新啟動，若持續發生請修復 WebView2 Runtime。");
 }
 };
 core.Settings.IsPasswordAutosaveEnabled=false;core.Settings.IsGeneralAutofillEnabled=false;
 core.Settings.IsStatusBarEnabled=false;
#if !TEST
 core.Settings.AreDevToolsEnabled=false;
 core.Settings.AreBrowserAcceleratorKeysEnabled=false;
#endif
 core.HistoryChanged+=delegate{back.Enabled=core.CanGoBack;forward.Enabled=core.CanGoForward;};
 core.NavigationStarting+=(s,e)=>{
 Uri dest;
 if(!Uri.TryCreate(e.Uri,UriKind.Absolute,out dest)||!(Same(dest)||Ticket(dest)||dest.Scheme=="blob"||dest.AbsoluteUri=="about:blank"))e.Cancel=true;
 };
 core.NewWindowRequested+=(s,e)=>{
 e.Handled=true;Uri target;
 if(Uri.TryCreate(e.Uri,UriKind.Absolute,out target)&&(Same(target)||Ticket(target)))BeginInvoke(new Action(()=>core.Navigate(target.AbsoluteUri)));
 };
 core.NavigationCompleted+=(s,e)=>{
 if(!e.IsSuccess){
 if(e.WebErrorStatus!=CoreWebView2WebErrorStatus.OperationCanceled&&e.WebErrorStatus!=CoreWebView2WebErrorStatus.ConnectionAborted)
 ShowServer("無法載入 MyCloud，請確認服務與網址。"+e.WebErrorStatus);
 return;
 }
 Uri shown;if(!Uri.TryCreate(core.Source,UriKind.Absolute,out shown)||!Same(shown))return;
#if !TEST
 try{File.WriteAllText(ServerFile,origin.GetLeftPart(UriPartial.Authority));}catch(IOException){}
#endif
 };
 core.DownloadStarting+=(s,e)=>{
 var op=e.DownloadOperation;active++;downloads.Text="下載中 ("+active+")";
 bool done=false;
 op.StateChanged+=delegate{
 if(done||op.State==CoreWebView2DownloadState.InProgress)return;
 done=true;active=Math.Max(0,active-1);downloads.Text=active==0?"下載清單":"下載中 ("+active+")";
 };
 };
 ready=true;ShowServer("");
#if TEST
 core.ProcessFailed+=(s,e)=>Console.Error.WriteLine("process "+e.ProcessFailedKind+" "+e.Reason+" "+e.ExitCode);
 core.NavigationCompleted+=(s,e)=>Console.Error.WriteLine("navigation "+e.IsSuccess+" "+e.WebErrorStatus);
 await Test();
#else
 if(File.Exists(ServerFile)){url.Text=File.ReadAllText(ServerFile).Trim();Open();}
#endif
 }catch(Exception e){
#if TEST
 Console.Error.WriteLine(e);Environment.ExitCode=1;Close();
#else
 ShowServer("無法啟動。請確認已安裝 Microsoft Edge WebView2 Runtime。"+e.Message);
#endif
 }
 }
#if TEST
 async Task Test(){
 Uri u;
 if(Valid("http://example.org",out u)||!Valid("http://127.0.0.1:8080",out u)||!Valid("https://example.org",out u))throw new Exception("URL rules");
 core.SetVirtualHostNameToFolderMapping("desktop.test",Path.GetFullPath("web/dist"),CoreWebView2HostResourceAccessKind.Allow);
 core.AddWebResourceRequestedFilter("https://desktop.test/*",CoreWebView2WebResourceContext.All);
 core.WebResourceRequested+=(s,e)=>{
 var path=new Uri(e.Request.Uri).AbsolutePath;Console.Error.WriteLine(path);
 if(path=="/drives"||path=="/login"){
 e.Response=core.Environment.CreateWebResourceResponse(new MemoryStream(File.ReadAllBytes("web/dist/index.html")),200,"OK","Content-Type: text/html");return;}
 if(!path.StartsWith("/api/"))return;
 var json=path.EndsWith("/status")?"{\"initialized\":true,\"app_name\":\"MyCloud\"}":"{}";
 e.Response=core.Environment.CreateWebResourceResponse(new MemoryStream(System.Text.Encoding.UTF8.GetBytes(json)),path=="/api/v1/me"?401:200,"Mock","Content-Type: application/json");
 };
 url.Text="https://desktop.test";Open();
 for(int i=0;i<60;i++){
 await Task.Delay(200);
 if(await core.ExecuteScriptAsync("!!document.querySelector('input[type=password]')")=="true"){Console.WriteLine("MyCloud login rendered");Close();return;}
 }
 throw new Exception("Login did not render "+core.Source+" "+await core.ExecuteScriptAsync("document.body.innerText.slice(0,200)"));
 }
#endif
}


